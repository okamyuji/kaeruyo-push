package ddbstore_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/okamyuji/kaeruyo-push/backend/internal/ddbstore"
	"github.com/okamyuji/kaeruyo-push/backend/internal/kaeruyo"
)

var now = time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)

// newStore flociに使い捨てのテーブルを作る。KAERUYO_DDB_ENDPOINT がなければ飛ばす
func newStore(t *testing.T) *ddbstore.Store {
	t.Helper()
	endpoint := os.Getenv("KAERUYO_DDB_ENDPOINT")
	if endpoint == "" {
		t.Skip("KAERUYO_DDB_ENDPOINT is not set; start floci with compose.yaml")
	}
	cfg, err := config.LoadDefaultConfig(t.Context(),
		config.WithRegion("ap-northeast-1"),
		config.WithCredentialsProvider(aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{AccessKeyID: "test", SecretAccessKey: "test"}, nil
		})),
	)
	if err != nil {
		t.Fatal(err)
	}
	api := dynamodb.NewFromConfig(cfg, func(o *dynamodb.Options) { o.BaseEndpoint = aws.String(endpoint) })
	table := fmt.Sprintf("kaeruyo-test-%d", time.Now().UnixNano())
	if _, err := api.CreateTable(t.Context(), &dynamodb.CreateTableInput{
		TableName:            aws.String(table),
		AttributeDefinitions: []types.AttributeDefinition{{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS}},
		KeySchema:            []types.KeySchemaElement{{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash}},
		BillingMode:          types.BillingModePayPerRequest,
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = api.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(table)})
	})
	return ddbstore.New(api, table)
}

func device(id, group string) kaeruyo.Device {
	return kaeruyo.Device{ID: id, SecretHash: "h-" + id, Platform: kaeruyo.Android, Name: "名前" + id, EndpointARN: "arn:" + id, GroupID: group}
}

func mustCreate(t *testing.T, s *ddbstore.Store, ds ...kaeruyo.Device) {
	t.Helper()
	for _, d := range ds {
		if err := s.CreateDevice(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
}

func memberIDs(t *testing.T, s *ddbstore.Store, group string) (owner string, ids []string) {
	t.Helper()
	g, err := s.Group(t.Context(), group)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range g.Members {
		ids = append(ids, m.ID)
	}
	return g.OwnerID, ids
}

func TestCreateDeviceWritesDeviceOwnGroupAndEndpointIndex(t *testing.T) {
	s := newStore(t)
	d := device("a", "ga")

	mustCreate(t, s, d)

	got, err := s.Device(t.Context(), "a")
	if err != nil || got != d {
		t.Fatalf("got %+v, %v", got, err)
	}
	byEP, err := s.DeviceByEndpoint(t.Context(), "arn:a")
	if err != nil || byEP != d {
		t.Fatalf("by endpoint %+v, %v", byEP, err)
	}
	if owner, ids := memberIDs(t, s, "ga"); owner != "a" || !slices.Equal(ids, []string{"a"}) {
		t.Fatalf("group %s %v", owner, ids)
	}
}

func TestCreateDeviceRefusesAnExistingID(t *testing.T) {
	s := newStore(t)
	mustCreate(t, s, device("a", "ga"))

	if err := s.CreateDevice(t.Context(), device("a", "gb")); err == nil {
		t.Fatal("want error")
	}
}

func TestMissingItemsAreNotFound(t *testing.T) {
	s := newStore(t)
	mustCreate(t, s, device("a", "ga"))
	if err := s.DeleteDevice(t.Context(), device("a", "ga")); err != nil {
		t.Fatal(err)
	}

	_, errD := s.Device(t.Context(), "a")
	_, errE := s.DeviceByEndpoint(t.Context(), "arn:a")
	_, errN := s.DeviceByEndpoint(t.Context(), "arn:none")
	_, errI := s.Invite(t.Context(), "nope")

	for i, err := range []error{errD, errE, errN, errI} {
		if !errors.Is(err, kaeruyo.ErrNotFound) {
			t.Fatalf("%d: got %v", i, err)
		}
	}
}

func TestUpdateDeviceMovesTheEndpointIndex(t *testing.T) {
	s := newStore(t)
	d := device("a", "ga")
	mustCreate(t, s, d)
	d.Name, d.EndpointARN, d.Platform = "新しい名前", "arn:new", kaeruyo.IOS

	if err := s.UpdateDevice(t.Context(), d, "arn:a"); err != nil {
		t.Fatal(err)
	}

	if got, _ := s.Device(t.Context(), "a"); got != d {
		t.Fatalf("got %+v", got)
	}
	if got, err := s.DeviceByEndpoint(t.Context(), "arn:new"); err != nil || got.ID != "a" {
		t.Fatalf("new index %+v, %v", got, err)
	}
	if _, err := s.DeviceByEndpoint(t.Context(), "arn:a"); !errors.Is(err, kaeruyo.ErrNotFound) {
		t.Fatalf("old index must be gone: %v", err)
	}
	if err := s.UpdateDevice(t.Context(), d, d.EndpointARN); err != nil {
		t.Fatalf("same endpoint: %v", err)
	}
	if err := s.UpdateDevice(t.Context(), device("ghost", "g"), "arn:ghost"); err == nil {
		t.Fatal("updating a missing device must fail")
	}
}

func TestDeleteDeviceRemovesItFromItsGroup(t *testing.T) {
	s := newStore(t)
	a, b := device("a", "ga"), device("b", "gb")
	mustCreate(t, s, a, b)
	if err := s.CreateInvite(t.Context(), kaeruyo.Invite{Code: "c1", GroupID: "ga", ExpiresAt: now.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err := s.Join(t.Context(), b, kaeruyo.Invite{Code: "c1", GroupID: "ga"}, now); err != nil {
		t.Fatal(err)
	}
	b.GroupID = "ga"

	if err := s.DeleteDevice(t.Context(), b); err != nil {
		t.Fatal(err)
	}

	if _, ids := memberIDs(t, s, "ga"); !slices.Equal(ids, []string{"a"}) {
		t.Fatalf("members %v", ids)
	}
}

func TestInviteRoundTripKeepsSecondPrecision(t *testing.T) {
	s := newStore(t)
	inv := kaeruyo.Invite{Code: "c1", GroupID: "ga", InviterID: "a", InviterName: "ゆうじ", ExpiresAt: now.Add(5 * time.Minute)}

	if err := s.CreateInvite(t.Context(), inv); err != nil {
		t.Fatal(err)
	}

	got, err := s.Invite(t.Context(), "c1")
	if err != nil || got.Code != inv.Code || got.GroupID != inv.GroupID || got.InviterID != "a" || got.InviterName != "ゆうじ" || !got.ExpiresAt.Equal(inv.ExpiresAt) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if err := s.CreateInvite(t.Context(), inv); err == nil {
		t.Fatal("a code must not be reused")
	}
}

// joinSetup AとBを作り、Aのグループへの招待c1を発行する
func joinSetup(t *testing.T) (*ddbstore.Store, kaeruyo.Device, kaeruyo.Invite) {
	t.Helper()
	s := newStore(t)
	b := device("b", "gb")
	mustCreate(t, s, device("a", "ga"), b)
	inv := kaeruyo.Invite{Code: "c1", GroupID: "ga", InviterID: "a", ExpiresAt: now.Add(time.Minute)}
	if err := s.CreateInvite(t.Context(), inv); err != nil {
		t.Fatal(err)
	}
	return s, b, inv
}

func TestJoinMovesDeviceAndConsumesInvite(t *testing.T) {
	s, b, inv := joinSetup(t)

	if err := s.Join(t.Context(), b, inv, now); err != nil {
		t.Fatal(err)
	}

	if owner, ids := memberIDs(t, s, "ga"); owner != "a" || !slices.Equal(ids, []string{"a", "b"}) {
		t.Fatalf("new group %s %v", owner, ids)
	}
	if _, ids := memberIDs(t, s, "gb"); len(ids) != 0 {
		t.Fatalf("old group %v", ids)
	}
	if got, _ := s.Device(t.Context(), "b"); got.GroupID != "ga" {
		t.Fatalf("device group %q", got.GroupID)
	}
	if _, err := s.Invite(t.Context(), "c1"); !errors.Is(err, kaeruyo.ErrNotFound) {
		t.Fatalf("invite must be consumed: %v", err)
	}
}

func TestJoinWithUsedOrExpiredInviteIsGoneAndChangesNothing(t *testing.T) {
	s, b, inv := joinSetup(t)

	if err := s.Join(t.Context(), b, inv, inv.ExpiresAt); !errors.Is(err, kaeruyo.ErrInviteGone) {
		t.Fatalf("expired: got %v", err)
	}
	if got, _ := s.Device(t.Context(), "b"); got.GroupID != "gb" {
		t.Fatal("failed join must not move the device")
	}
	if err := s.Join(t.Context(), b, kaeruyo.Invite{Code: "used", GroupID: "ga"}, now); !errors.Is(err, kaeruyo.ErrInviteGone) {
		t.Fatalf("missing: got %v", err)
	}
}

func TestJoinStopsAtTenMembers(t *testing.T) {
	s, b, inv := joinSetup(t)
	for i := range 9 {
		d := device(fmt.Sprintf("m%d", i), fmt.Sprintf("g%d", i))
		mustCreate(t, s, d)
		code := fmt.Sprintf("k%d", i)
		if err := s.CreateInvite(t.Context(), kaeruyo.Invite{Code: code, GroupID: "ga", ExpiresAt: now.Add(time.Minute)}); err != nil {
			t.Fatal(err)
		}
		if err := s.Join(t.Context(), d, kaeruyo.Invite{Code: code, GroupID: "ga"}, now); err != nil {
			t.Fatalf("member %d: %v", i+2, err)
		}
	}

	if err := s.Join(t.Context(), b, inv, now); !errors.Is(err, kaeruyo.ErrGroupFull) {
		t.Fatalf("11th member: got %v", err)
	}
	if _, err := s.Invite(t.Context(), "c1"); err != nil {
		t.Fatalf("a refused join must keep the invite: %v", err)
	}
}

func TestJoinWithStaleDeviceIsConflict(t *testing.T) {
	s, b, inv := joinSetup(t)
	b.GroupID = "somewhere-else"

	if err := s.Join(t.Context(), b, inv, now); !errors.Is(err, kaeruyo.ErrConflict) {
		t.Fatalf("got %v", err)
	}
}

func TestLeaveMovesDeviceIntoANewGroupAsOwner(t *testing.T) {
	s, b, inv := joinSetup(t)
	if err := s.Join(t.Context(), b, inv, now); err != nil {
		t.Fatal(err)
	}
	b.GroupID = "ga"

	if err := s.Leave(t.Context(), b, "gnew"); err != nil {
		t.Fatal(err)
	}

	if owner, ids := memberIDs(t, s, "gnew"); owner != "b" || !slices.Equal(ids, []string{"b"}) {
		t.Fatalf("new group %s %v", owner, ids)
	}
	if _, ids := memberIDs(t, s, "ga"); !slices.Equal(ids, []string{"a"}) {
		t.Fatalf("old group %v", ids)
	}
	if err := s.Leave(t.Context(), b, "gnew2"); !errors.Is(err, kaeruyo.ErrConflict) {
		t.Fatalf("stale leave: got %v", err)
	}
}

func TestGroupListsOwnerFirstThenByName(t *testing.T) {
	s := newStore(t)
	owner := device("z", "g")
	owner.Name = "ん"
	mustCreate(t, s, owner)
	for _, n := range []string{"う", "あ", "い"} {
		d := device(n, "g-"+n)
		d.Name = n
		mustCreate(t, s, d)
		if err := s.CreateInvite(t.Context(), kaeruyo.Invite{Code: "c" + n, GroupID: "g", ExpiresAt: now.Add(time.Minute)}); err != nil {
			t.Fatal(err)
		}
		if err := s.Join(t.Context(), d, kaeruyo.Invite{Code: "c" + n, GroupID: "g"}, now); err != nil {
			t.Fatal(err)
		}
	}

	g, err := s.Group(t.Context(), "g")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range g.Members {
		got = append(got, m.Name)
	}
	if !slices.Equal(got, []string{"ん", "あ", "い", "う"}) {
		t.Fatalf("order %v", got)
	}
	if missing, err := s.Group(t.Context(), "none"); err != nil || len(missing.Members) != 0 {
		t.Fatalf("missing group %+v, %v", missing, err)
	}
}
