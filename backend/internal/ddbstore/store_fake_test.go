package ddbstore_test

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/okamyuji/kaeruyo-push/backend/internal/ddbstore"
	"github.com/okamyuji/kaeruyo-push/backend/internal/kaeruyo"
)

var errAWS = errors.New("aws down")

// fakeAPI flociでは起こせない応答を返す
type fakeAPI struct {
	getItem     map[string]types.AttributeValue
	getErr      error
	batchErr    error
	unprocessed int // UnprocessedKeys を返す回数
	batchCalls  int
	txErr       error
}

func (f *fakeAPI) GetItem(context.Context, *dynamodb.GetItemInput, ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
	return &dynamodb.GetItemOutput{Item: f.getItem}, f.getErr
}

func (f *fakeAPI) PutItem(context.Context, *dynamodb.PutItemInput, ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error) {
	return &dynamodb.PutItemOutput{}, nil
}

func (f *fakeAPI) BatchGetItem(_ context.Context, in *dynamodb.BatchGetItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.BatchGetItemOutput, error) {
	f.batchCalls++
	if f.batchErr != nil {
		return nil, f.batchErr
	}
	out := &dynamodb.BatchGetItemOutput{Responses: map[string][]map[string]types.AttributeValue{
		"t": {{"pk": &types.AttributeValueMemberS{Value: "DEV#x"}}},
	}}
	if f.batchCalls <= f.unprocessed {
		out.UnprocessedKeys = in.RequestItems
	}
	return out, nil
}

func (f *fakeAPI) TransactWriteItems(context.Context, *dynamodb.TransactWriteItemsInput, ...func(*dynamodb.Options)) (*dynamodb.TransactWriteItemsOutput, error) {
	return &dynamodb.TransactWriteItemsOutput{}, f.txErr
}

func groupWith(ids ...string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "GRP#g"}, "memberIds": &types.AttributeValueMemberSS{Value: ids}}
}

func TestReadErrorsAreReturned(t *testing.T) {
	s := ddbstore.New(&fakeAPI{getErr: errAWS}, "t")
	_, errD := s.Device(t.Context(), "a")
	_, errG := s.Group(t.Context(), "g")
	_, errI := s.Invite(t.Context(), "c")
	for i, err := range []error{errD, errG, errI} {
		if !errors.Is(err, errAWS) {
			t.Fatalf("%d: got %v", i, err)
		}
	}
}

func TestInviteWithoutExpiryIsAnError(t *testing.T) {
	s := ddbstore.New(&fakeAPI{getItem: map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "INV#c"}}}, "t")
	if _, err := s.Invite(t.Context(), "c"); err == nil {
		t.Fatal("want error")
	}
}

func TestGroupWithoutOwnerOrMembersIsEmpty(t *testing.T) {
	s := ddbstore.New(&fakeAPI{getItem: map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "GRP#g"}}}, "t")
	g, err := s.Group(t.Context(), "g")
	if err != nil || g.OwnerID != "" || len(g.Members) != 0 {
		t.Fatalf("got %+v, %v", g, err)
	}
}

func TestGroupRereadsUnprocessedKeys(t *testing.T) {
	f := &fakeAPI{getItem: groupWith("x"), unprocessed: 1}
	g, err := ddbstore.New(f, "t").Group(t.Context(), "g")
	if err != nil || f.batchCalls != 2 || len(g.Members) != 2 {
		t.Fatalf("got %+v, %v, calls %d", g, err, f.batchCalls)
	}
}

func TestGroupGivesUpWhenKeysStayUnprocessed(t *testing.T) {
	f := &fakeAPI{getItem: groupWith("x"), unprocessed: 99}
	if _, err := ddbstore.New(f, "t").Group(t.Context(), "g"); err == nil || f.batchCalls != 5 {
		t.Fatalf("got %v after %d calls", err, f.batchCalls)
	}
}

func TestGroupReportsBatchError(t *testing.T) {
	f := &fakeAPI{getItem: groupWith("x"), batchErr: errAWS}
	if _, err := ddbstore.New(f, "t").Group(t.Context(), "g"); !errors.Is(err, errAWS) {
		t.Fatalf("got %v", err)
	}
}

func TestTransactionErrorsThatAreNotConditionFailures(t *testing.T) {
	d := kaeruyo.Device{ID: "a", GroupID: "g"}
	plain := ddbstore.New(&fakeAPI{txErr: errAWS}, "t")
	if err := plain.Join(t.Context(), d, kaeruyo.Invite{Code: "c", GroupID: "h"}, now); !errors.Is(err, errAWS) {
		t.Fatalf("plain error must pass through: %v", err)
	}
	busy := &types.TransactionCanceledException{CancellationReasons: []types.CancellationReason{{Code: new("None")}, {Code: new("TransactionConflict")}}}
	conflict := ddbstore.New(&fakeAPI{txErr: busy}, "t")
	if err := conflict.Leave(t.Context(), d, "h"); !errors.Is(err, kaeruyo.ErrConflict) {
		t.Fatalf("got %v", err)
	}
}

func TestConditionFailureBeyondTheGivenErrorsIsConflict(t *testing.T) {
	d := kaeruyo.Device{ID: "a", GroupID: "g"}
	first := &types.TransactionCanceledException{CancellationReasons: []types.CancellationReason{{Code: new("ConditionalCheckFailed")}}}
	if err := ddbstore.New(&fakeAPI{txErr: first}, "t").Leave(t.Context(), d, "h"); !errors.Is(err, kaeruyo.ErrConflict) {
		t.Fatalf("leave: got %v", err)
	}
	third := &types.TransactionCanceledException{CancellationReasons: []types.CancellationReason{{Code: new("None")}, {Code: new("None")}, {Code: new("ConditionalCheckFailed")}}}
	if err := ddbstore.New(&fakeAPI{txErr: third}, "t").Join(t.Context(), d, kaeruyo.Invite{Code: "c", GroupID: "h"}, now); !errors.Is(err, kaeruyo.ErrConflict) {
		t.Fatalf("join: got %v", err)
	}
}
