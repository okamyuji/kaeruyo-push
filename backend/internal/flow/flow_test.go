// Package flow_test flociの上で、登録から送信までをServiceとAWS実装を組み合わせて通しで確かめる
package flow_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ddbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	snstypes "github.com/aws/aws-sdk-go-v2/service/sns/types"

	"github.com/okamyuji/kaeruyo-push/backend/internal/ddbstore"
	"github.com/okamyuji/kaeruyo-push/backend/internal/kaeruyo"
	"github.com/okamyuji/kaeruyo-push/backend/internal/snsgw"
)

// recording 実際のSNSへ送ったうえで、成功した宛先を覚える
type recording struct {
	*snsgw.Gateway
	pushed []string
}

func (r *recording) Push(ctx context.Context, arn string, n kaeruyo.Notification) error {
	if err := r.Gateway.Push(ctx, arn, n); err != nil {
		return err
	}
	r.pushed = append(r.pushed, arn)
	return nil
}

type env struct {
	svc        *kaeruyo.Service
	push       *recording
	sns        *sns.Client
	androidApp string
}

func setup(t *testing.T) env {
	t.Helper()
	endpoint := os.Getenv("KAERUYO_DDB_ENDPOINT")
	if endpoint == "" {
		t.Skip("KAERUYO_DDB_ENDPOINT is not set; start floci with compose.yaml")
	}
	ctx := t.Context()
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion("ap-northeast-1"),
		config.WithCredentialsProvider(aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{AccessKeyID: "test", SecretAccessKey: "test"}, nil
		})))
	if err != nil {
		t.Fatal(err)
	}
	base := aws.String(endpoint)
	db := dynamodb.NewFromConfig(cfg, func(o *dynamodb.Options) { o.BaseEndpoint = base })
	sc := sns.NewFromConfig(cfg, func(o *sns.Options) { o.BaseEndpoint = base })
	suffix := fmt.Sprint(time.Now().UnixNano())
	table := "kaeruyo-flow-" + suffix
	if _, err := db.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName:            aws.String(table),
		AttributeDefinitions: []ddbtypes.AttributeDefinition{{AttributeName: aws.String("pk"), AttributeType: ddbtypes.ScalarAttributeTypeS}},
		KeySchema:            []ddbtypes.KeySchemaElement{{AttributeName: aws.String("pk"), KeyType: ddbtypes.KeyTypeHash}},
		BillingMode:          ddbtypes.BillingModePayPerRequest,
	}); err != nil {
		t.Fatal(err)
	}
	app := func(name, platform string) string {
		out, err := sc.CreatePlatformApplication(ctx, &sns.CreatePlatformApplicationInput{
			Name: aws.String(name + suffix), Platform: aws.String(platform), Attributes: map[string]string{"PlatformCredential": "not-a-real-key"},
		})
		if err != nil {
			t.Fatal(err)
		}
		return *out.PlatformApplicationArn
	}
	androidApp := app("android", "GCM")
	push := &recording{Gateway: snsgw.New(sc, app("ios", "APNS_SANDBOX"), app("ios-production", "APNS"), androidApp)}
	svc := kaeruyo.NewService(kaeruyo.Deps{
		Store: ddbstore.New(db, table), Push: push, Now: time.Now, NewID: rand.Text,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return env{svc: svc, push: push, sns: sc, androidApp: androidApp}
}

func (e env) register(t *testing.T, platform, token, name string) (kaeruyo.Credentials, string) {
	t.Helper()
	r, err := e.svc.Register(t.Context(), nil, platform, token, name)
	if err != nil {
		t.Fatal(err)
	}
	c := kaeruyo.Credentials{ID: r.DeviceID, Secret: r.Secret}
	ms, err := e.svc.Group(t.Context(), c)
	if err != nil || len(ms) != 1 || !ms[0].Owner {
		t.Fatalf("new device must own a group of one: %+v, %v", ms, err)
	}
	return c, r.DeviceID
}

func (e env) send(t *testing.T, c kaeruyo.Credentials) (kaeruyo.SendResult, int) {
	t.Helper()
	e.push.pushed = nil
	r, err := e.svc.Send(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	return r, len(e.push.pushed)
}

// pair Bを招待で参加させ、参加の通知が管理者だけに届いたことを確かめる
func (e env) pair(t *testing.T, a, b kaeruyo.Credentials) kaeruyo.Invite {
	t.Helper()
	ctx := t.Context()
	inv, err := e.svc.CreateInvite(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := e.svc.PreviewInvite(ctx, b, inv.Code); err != nil || p.InviterName != "ゆうじ" || p.ClosesGroup {
		t.Fatalf("preview %+v, %v", p, err)
	}
	e.push.pushed = nil
	if names, err := e.svc.Join(ctx, b, inv.Code); err != nil || !slices.Equal(names, []string{"ゆうじ", "はなこ"}) {
		t.Fatalf("join %v, %v", names, err)
	}
	if len(e.push.pushed) != 1 {
		t.Fatalf("join notification must reach only the owner: %v", e.push.pushed)
	}
	return inv
}

func (e env) wantSent(t *testing.T, from kaeruyo.Credentials, want kaeruyo.SendResult) {
	t.Helper()
	if r, n := e.send(t, from); r != want || n != want.Sent {
		t.Fatalf("got %+v pushed %d, want %+v", r, n, want)
	}
}

func TestInviteJoinSendOnFloci(t *testing.T) {
	e := setup(t)
	a, _ := e.register(t, "ios", "0a1b2c", "ゆうじ")
	b, _ := e.register(t, "android", "fcm-b", "はなこ")
	outsider, _ := e.register(t, "android", "fcm-x", "よそ")

	inv := e.pair(t, a, b)

	if _, err := e.svc.Join(t.Context(), outsider, inv.Code); !errors.Is(err, kaeruyo.ErrInviteGone) {
		t.Fatalf("second use of the invite: %v", err)
	}
	e.wantSent(t, a, kaeruyo.SendResult{Sent: 1})
	e.wantSent(t, b, kaeruyo.SendResult{Sent: 1})
}

func TestOwnerRemovesMemberOnFloci(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	a, _ := e.register(t, "ios", "0a1b2c", "ゆうじ")
	b, bID := e.register(t, "android", "fcm-b", "はなこ")
	e.pair(t, a, b)

	if _, err := e.svc.Remove(ctx, b, bID); !errors.Is(err, kaeruyo.ErrNotOwner) {
		t.Fatalf("member removing: %v", err)
	}
	if _, err := e.svc.Remove(ctx, a, bID); err != nil {
		t.Fatal(err)
	}
	e.wantSent(t, a, kaeruyo.SendResult{})
}

// disable このテストのAndroidアプリで、指定したトークンのエンドポイントを無効にする。FCMがトークンを拒んだ状態を作るため
func (e env) disable(t *testing.T, token string) {
	t.Helper()
	ctx := t.Context()
	eps, err := e.sns.ListEndpointsByPlatformApplication(ctx, &sns.ListEndpointsByPlatformApplicationInput{PlatformApplicationArn: aws.String(e.androidApp)})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(eps.Endpoints, func(ep snstypes.Endpoint) bool { return ep.Attributes["Token"] == token })
	if i < 0 {
		t.Fatalf("no endpoint for %s", token)
	}
	if _, err := e.sns.SetEndpointAttributes(ctx, &sns.SetEndpointAttributesInput{EndpointArn: eps.Endpoints[i].EndpointArn, Attributes: map[string]string{"Enabled": "false"}}); err != nil {
		t.Fatal(err)
	}
}

func TestDisabledEndpointIsSkippedOnFloci(t *testing.T) {
	e := setup(t)
	a, _ := e.register(t, "ios", "0a1b2c", "ゆうじ")
	b, _ := e.register(t, "android", "fcm-b", "はなこ")
	e.pair(t, a, b)

	e.disable(t, "fcm-b")

	e.wantSent(t, a, kaeruyo.SendResult{Skipped: 1})
}

func TestOwnerLeavingClosesTheGroupOnFloci(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	a, _ := e.register(t, "ios", "0a1b2c", "ゆうじ")
	b, _ := e.register(t, "android", "fcm-b", "はなこ")
	c, _ := e.register(t, "android", "fcm-c", "けんた")
	for _, who := range []kaeruyo.Credentials{b, c} {
		inv, _ := e.svc.CreateInvite(ctx, a)
		if _, err := e.svc.Join(ctx, who, inv.Code); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := e.svc.Leave(ctx, a); err != nil {
		t.Fatal(err)
	}

	for _, who := range []kaeruyo.Credentials{a, b, c} {
		ms, err := e.svc.Group(ctx, who)
		if err != nil || len(ms) != 1 || !ms[0].Self || !ms[0].Owner {
			t.Fatalf("after close each device is alone: %+v, %v", ms, err)
		}
	}
}
