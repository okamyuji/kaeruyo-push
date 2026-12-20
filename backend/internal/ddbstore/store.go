// Package ddbstore DynamoDBの1テーブルで kaeruyo.Store を実装する
package ddbstore

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/okamyuji/kaeruyo-push/backend/internal/kaeruyo"
)

const (
	maxMembers = 10
	// batchAttempts BatchGetItemが処理しきれなかったキーを読み直す回数の上限
	batchAttempts = 5
)

// API 使うDynamoDBの操作だけを集めたもの
type API interface {
	GetItem(context.Context, *dynamodb.GetItemInput, ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	PutItem(context.Context, *dynamodb.PutItemInput, ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error)
	BatchGetItem(context.Context, *dynamodb.BatchGetItemInput, ...func(*dynamodb.Options)) (*dynamodb.BatchGetItemOutput, error)
	TransactWriteItems(context.Context, *dynamodb.TransactWriteItemsInput, ...func(*dynamodb.Options)) (*dynamodb.TransactWriteItemsOutput, error)
}

type item = map[string]types.AttributeValue

type Store struct {
	api   API
	table *string
}

func New(api API, table string) *Store {
	return &Store{api: api, table: aws.String(table)}
}

func (st *Store) Device(ctx context.Context, id string) (kaeruyo.Device, error) {
	it, err := st.get(ctx, "DEV#", id)
	if err != nil {
		return kaeruyo.Device{}, err
	}
	return toDevice(it), nil
}

func (st *Store) DeviceByEndpoint(ctx context.Context, endpointARN string) (kaeruyo.Device, error) {
	it, err := st.get(ctx, "EPT#", endpointARN)
	if err != nil {
		return kaeruyo.Device{}, err
	}
	return st.Device(ctx, str(it, "deviceId"))
}

func (st *Store) CreateDevice(ctx context.Context, d kaeruyo.Device) error {
	return st.write(ctx, "create device",
		st.put(deviceItem(d), "attribute_not_exists(pk)"),
		st.put(groupItem(d.GroupID, d.ID), "attribute_not_exists(pk)"),
		st.put(endpointItem(d), ""),
	)
}

func (st *Store) UpdateDevice(ctx context.Context, d kaeruyo.Device, oldEndpointARN string) error {
	items := []types.TransactWriteItem{st.put(deviceItem(d), "attribute_exists(pk)")}
	if oldEndpointARN != d.EndpointARN {
		items = append(items, st.del(key("EPT#", oldEndpointARN), "", nil), st.put(endpointItem(d), ""))
	}
	return st.write(ctx, "update device", items...)
}

// DeleteDevice エンドポイントの索引は消さない。消す理由になった新しい端末の登録が上書きするため
func (st *Store) DeleteDevice(ctx context.Context, d kaeruyo.Device) error {
	return st.write(ctx, "delete device",
		st.del(key("DEV#", d.ID), "", nil),
		st.update(key("GRP#", d.GroupID), "DELETE memberIds :me", "", item{":me": ss(d.ID)}),
	)
}

// Group 管理者を先頭に、ほかは名前の順で返す。項目がなければメンバーのいないグループとして返す
func (st *Store) Group(ctx context.Context, groupID string) (kaeruyo.Group, error) {
	g := kaeruyo.Group{ID: groupID}
	it, err := st.get(ctx, "GRP#", groupID)
	if errors.Is(err, kaeruyo.ErrNotFound) {
		return g, nil
	}
	if err != nil {
		return g, err
	}
	g.OwnerID = str(it, "ownerId")
	var ids []string
	if v, ok := it["memberIds"].(*types.AttributeValueMemberSS); ok {
		ids = v.Value
	}
	if g.Members, err = st.devices(ctx, ids); err != nil {
		return g, err
	}
	slices.SortFunc(g.Members, func(a, b kaeruyo.Device) int {
		return cmp.Compare(sortKey(a, g.OwnerID), sortKey(b, g.OwnerID))
	})
	return g, nil
}

func (st *Store) CreateInvite(ctx context.Context, inv kaeruyo.Invite) error {
	exp := num(inv.ExpiresAt.Unix())
	_, err := st.api.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: st.table,
		Item: item{
			"pk": s("INV#" + inv.Code), "groupId": s(inv.GroupID), "inviterId": s(inv.InviterID),
			"inviterName": s(inv.InviterName), "expiresAt": exp, "ttl": exp,
		},
		ConditionExpression: aws.String("attribute_not_exists(pk)"),
	})
	if err != nil {
		return fmt.Errorf("create invite: %w", err)
	}
	return nil
}

func (st *Store) Invite(ctx context.Context, code string) (kaeruyo.Invite, error) {
	it, err := st.get(ctx, "INV#", code)
	if err != nil {
		return kaeruyo.Invite{}, err
	}
	exp, err := strconv.ParseInt(numStr(it, "expiresAt"), 10, 64)
	if err != nil {
		return kaeruyo.Invite{}, fmt.Errorf("invite expiresAt: %w", err)
	}
	return kaeruyo.Invite{
		Code: code, GroupID: str(it, "groupId"), InviterID: str(it, "inviterId"),
		InviterName: str(it, "inviterName"), ExpiresAt: time.Unix(exp, 0).UTC(),
	}, nil
}

// Join どれかの条件が外れたら全体を取り消す。招待の消費、人数の上限、端末の所属を1回で確かめるため
func (st *Store) Join(ctx context.Context, d kaeruyo.Device, inv kaeruyo.Invite, now time.Time) error {
	err := st.write(ctx, "join",
		st.del(key("INV#", inv.Code), "attribute_exists(pk) AND expiresAt > :now", item{":now": num(now.Unix())}),
		st.update(key("GRP#", inv.GroupID), "ADD memberIds :me",
			"attribute_exists(pk) AND (attribute_not_exists(memberIds) OR size(memberIds) < :max)",
			item{":me": ss(d.ID), ":max": num(maxMembers)}),
		st.update(key("GRP#", d.GroupID), "DELETE memberIds :me", "", item{":me": ss(d.ID)}),
		st.moveDevice(d, inv.GroupID),
	)
	return cancelReason(err, kaeruyo.ErrInviteGone, kaeruyo.ErrGroupFull)
}

func (st *Store) Leave(ctx context.Context, d kaeruyo.Device, newGroupID string) error {
	err := st.write(ctx, "leave",
		st.put(groupItem(newGroupID, d.ID), "attribute_not_exists(pk)"),
		st.update(key("GRP#", d.GroupID), "DELETE memberIds :me", "", item{":me": ss(d.ID)}),
		st.moveDevice(d, newGroupID),
	)
	return cancelReason(err)
}

// moveDevice 読んだ時点の所属のままであることを条件にする。途中で別の操作が所属を変えていたら取り消す
func (st *Store) moveDevice(d kaeruyo.Device, groupID string) types.TransactWriteItem {
	return st.update(key("DEV#", d.ID), "SET groupId = :new", "groupId = :old", item{":new": s(groupID), ":old": s(d.GroupID)})
}

// cancelReason 条件の外れた項目の位置で誤りを選ぶ。byIndex にない位置は ErrConflict にする
func cancelReason(err error, byIndex ...error) error {
	tce, ok := errors.AsType[*types.TransactionCanceledException](err)
	if !ok {
		return err
	}
	for i, r := range tce.CancellationReasons {
		if aws.ToString(r.Code) != "ConditionalCheckFailed" {
			continue
		}
		if i < len(byIndex) {
			return byIndex[i]
		}
		break
	}
	return kaeruyo.ErrConflict
}

func (st *Store) devices(ctx context.Context, ids []string) ([]kaeruyo.Device, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	keys := make([]item, len(ids))
	for i, id := range ids {
		keys[i] = key("DEV#", id)
	}
	req := map[string]types.KeysAndAttributes{*st.table: {Keys: keys, ConsistentRead: aws.Bool(true)}}
	var out []kaeruyo.Device
	for range batchAttempts {
		res, err := st.api.BatchGetItem(ctx, &dynamodb.BatchGetItemInput{RequestItems: req})
		if err != nil {
			return nil, fmt.Errorf("batch get devices: %w", err)
		}
		for _, it := range res.Responses[*st.table] {
			out = append(out, toDevice(it))
		}
		if len(res.UnprocessedKeys) == 0 {
			return out, nil
		}
		req = res.UnprocessedKeys
	}
	return nil, errors.New("batch get devices: unprocessed keys remain")
}

func (st *Store) get(ctx context.Context, prefix, id string) (item, error) {
	out, err := st.api.GetItem(ctx, &dynamodb.GetItemInput{TableName: st.table, Key: key(prefix, id), ConsistentRead: aws.Bool(true)})
	if err != nil {
		return nil, fmt.Errorf("get %s: %w", prefix, err)
	}
	if out.Item == nil {
		return nil, kaeruyo.ErrNotFound
	}
	return out.Item, nil
}

func (st *Store) write(ctx context.Context, what string, items ...types.TransactWriteItem) error {
	if _, err := st.api.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: items}); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

func (st *Store) put(it item, cond string) types.TransactWriteItem {
	return types.TransactWriteItem{Put: &types.Put{TableName: st.table, Item: it, ConditionExpression: optional(cond)}}
}

func (st *Store) del(k item, cond string, values item) types.TransactWriteItem {
	return types.TransactWriteItem{Delete: &types.Delete{TableName: st.table, Key: k, ConditionExpression: optional(cond), ExpressionAttributeValues: values}}
}

func (st *Store) update(k item, expr, cond string, values item) types.TransactWriteItem {
	return types.TransactWriteItem{Update: &types.Update{
		TableName: st.table, Key: k, UpdateExpression: aws.String(expr),
		ConditionExpression: optional(cond), ExpressionAttributeValues: values,
	}}
}

func deviceItem(d kaeruyo.Device) item {
	return item{
		"pk": s("DEV#" + d.ID), "secretHash": s(d.SecretHash), "platform": s(string(d.Platform)),
		"deviceName": s(d.Name), "endpointArn": s(d.EndpointARN), "groupId": s(d.GroupID),
	}
}

func toDevice(it item) kaeruyo.Device {
	return kaeruyo.Device{
		ID: strings.TrimPrefix(str(it, "pk"), "DEV#"), SecretHash: str(it, "secretHash"), Platform: kaeruyo.Platform(str(it, "platform")),
		Name: str(it, "deviceName"), EndpointARN: str(it, "endpointArn"), GroupID: str(it, "groupId"),
	}
}

func groupItem(groupID, ownerID string) item {
	return item{"pk": s("GRP#" + groupID), "ownerId": s(ownerID), "memberIds": ss(ownerID)}
}

func endpointItem(d kaeruyo.Device) item {
	return item{"pk": s("EPT#" + d.EndpointARN), "deviceId": s(d.ID)}
}

func key(prefix, id string) item { return item{"pk": s(prefix + id)} }

func s(v string) types.AttributeValue { return &types.AttributeValueMemberS{Value: v} }

func ss(v ...string) types.AttributeValue { return &types.AttributeValueMemberSS{Value: v} }

func num(v int64) types.AttributeValue {
	return &types.AttributeValueMemberN{Value: strconv.FormatInt(v, 10)}
}

func str(it item, k string) string {
	if v, ok := it[k].(*types.AttributeValueMemberS); ok {
		return v.Value
	}
	return ""
}

func numStr(it item, k string) string {
	if v, ok := it[k].(*types.AttributeValueMemberN); ok {
		return v.Value
	}
	return ""
}

func optional(v string) *string {
	if v == "" {
		return nil
	}
	return aws.String(v)
}

// sortKey 管理者を先頭に、ほかを名前の順に並べるための鍵
func sortKey(d kaeruyo.Device, ownerID string) string {
	if d.ID == ownerID {
		return ""
	}
	return "\x01" + d.Name
}
