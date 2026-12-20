package snsgw_test

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sns/types"

	"github.com/okamyuji/kaeruyo-push/backend/internal/kaeruyo"
	"github.com/okamyuji/kaeruyo-push/backend/internal/snsgw"
)

const (
	iosApp     = "arn:aws:sns:ap-northeast-1:123:app/APNS_SANDBOX/kaeruyo-ios"
	iosProdApp = "arn:aws:sns:ap-northeast-1:123:app/APNS/kaeruyo-ios-production"
	androidApp = "arn:aws:sns:ap-northeast-1:123:app/GCM/kaeruyo-android"
	endpoint   = "arn:aws:sns:ap-northeast-1:123:endpoint/APNS/kaeruyo-ios/e1"
)

type fakeSNS struct {
	arn     string
	enabled string
	failOn  string
	calls   []string
	create  *sns.CreatePlatformEndpointInput
	set     *sns.SetEndpointAttributesInput
	pub     *sns.PublishInput
	pubErr  error
}

var errBoom = errors.New("boom")

func (f *fakeSNS) step(name string) error {
	f.calls = append(f.calls, name)
	if f.failOn == name {
		return errBoom
	}
	return nil
}

func (f *fakeSNS) CreatePlatformEndpoint(_ context.Context, in *sns.CreatePlatformEndpointInput, _ ...func(*sns.Options)) (*sns.CreatePlatformEndpointOutput, error) {
	f.create = in
	return &sns.CreatePlatformEndpointOutput{EndpointArn: new(cmp.Or(f.arn, endpoint))}, f.step("create")
}

func (f *fakeSNS) GetEndpointAttributes(_ context.Context, in *sns.GetEndpointAttributesInput, _ ...func(*sns.Options)) (*sns.GetEndpointAttributesOutput, error) {
	if *in.EndpointArn != cmp.Or(f.arn, endpoint) {
		return nil, errors.New("wrong endpoint")
	}
	return &sns.GetEndpointAttributesOutput{Attributes: map[string]string{"Enabled": f.enabled}}, f.step("get")
}

func (f *fakeSNS) SetEndpointAttributes(_ context.Context, in *sns.SetEndpointAttributesInput, _ ...func(*sns.Options)) (*sns.SetEndpointAttributesOutput, error) {
	f.set = in
	return &sns.SetEndpointAttributesOutput{}, f.step("set")
}

func (f *fakeSNS) Publish(_ context.Context, in *sns.PublishInput, _ ...func(*sns.Options)) (*sns.PublishOutput, error) {
	f.pub = in
	if f.pubErr != nil {
		return nil, f.pubErr
	}
	return &sns.PublishOutput{MessageId: new("m-1")}, f.step("publish")
}

func newGateway(f *fakeSNS) *snsgw.Gateway {
	return snsgw.New(f, iosApp, iosProdApp, androidApp)
}

func TestCreateEndpointUsesIOSApplication(t *testing.T) {
	f := &fakeSNS{enabled: "true"}

	arn, err := newGateway(f).CreateEndpoint(t.Context(), kaeruyo.IOS, "0aff")

	if err != nil || arn != endpoint {
		t.Fatalf("got %q, %v", arn, err)
	}
	if *f.create.PlatformApplicationArn != iosApp || *f.create.Token != "0aff" {
		t.Fatalf("create %+v", f.create)
	}
	if f.set != nil {
		t.Fatal("enabled endpoint must not be re-enabled")
	}
}

func TestCreateEndpointUsesIOSProductionApplication(t *testing.T) {
	f := &fakeSNS{enabled: "true"}
	if _, err := newGateway(f).CreateEndpoint(t.Context(), kaeruyo.IOSProduction, "0aff"); err != nil {
		t.Fatal(err)
	}
	if *f.create.PlatformApplicationArn != iosProdApp {
		t.Fatalf("got %s", *f.create.PlatformApplicationArn)
	}
}

func TestCreateEndpointUsesAndroidApplication(t *testing.T) {
	f := &fakeSNS{enabled: "true"}
	if _, err := newGateway(f).CreateEndpoint(t.Context(), kaeruyo.Android, "tok"); err != nil {
		t.Fatal(err)
	}
	if *f.create.PlatformApplicationArn != androidApp {
		t.Fatalf("got %s", *f.create.PlatformApplicationArn)
	}
}

func TestCreateEndpointReEnablesDisabledEndpoint(t *testing.T) {
	f := &fakeSNS{enabled: "false"}
	if _, err := newGateway(f).CreateEndpoint(t.Context(), kaeruyo.IOS, "0aff"); err != nil {
		t.Fatal(err)
	}
	if f.set == nil || *f.set.EndpointArn != endpoint || f.set.Attributes["Enabled"] != "true" {
		t.Fatalf("set %+v", f.set)
	}
}

func TestCreateEndpointStopsAtFirstFailure(t *testing.T) {
	for _, step := range []string{"create", "get", "set"} {
		f := &fakeSNS{enabled: "false", failOn: step}
		_, err := newGateway(f).CreateEndpoint(t.Context(), kaeruyo.IOS, "0aff")
		if !errors.Is(err, errBoom) {
			t.Errorf("%s: got %v", step, err)
		}
		if last := f.calls[len(f.calls)-1]; last != step {
			t.Errorf("%s: kept going to %s", step, last)
		}
	}
}

type apns struct {
	Aps struct {
		Alert alertJSON `json:"alert"`
		Sound string    `json:"sound"`
	} `json:"aps"`
}

type fcm struct {
	FcmV1Message struct {
		Message struct {
			Notification alertJSON `json:"notification"`
			Android      struct {
				Priority string `json:"priority"`
			} `json:"android"`
		} `json:"message"`
	} `json:"fcmV1Message"`
}

// payload テストで読むSNSのメッセージの形
type payload interface {
	apns | fcm | map[string]string
}

func decode[T payload](t *testing.T, s string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("%v: %s", err, s)
	}
	return v
}

func publishedMessage(t *testing.T, n kaeruyo.Notification) map[string]string {
	t.Helper()
	f := &fakeSNS{}
	if err := newGateway(f).Push(t.Context(), endpoint, n); err != nil {
		t.Fatal(err)
	}
	p := f.pub
	if *p.TargetArn != endpoint || p.TopicArn != nil || *p.MessageStructure != "json" || p.MessageAttributes != nil {
		t.Fatalf("publish %+v", p)
	}
	return decode[map[string]string](t, *p.Message)
}

func TestPushPublishesAPNsPayload(t *testing.T) {
	msg := publishedMessage(t, kaeruyo.Notification{Title: "帰るよ", Body: "本文"})
	if msg["default"] != "本文" {
		t.Fatalf("default %q", msg["default"])
	}
	for _, key := range []string{"APNS_SANDBOX", "APNS"} {
		a := decode[apns](t, msg[key]).Aps
		if a.Alert.Title != "帰るよ" || a.Alert.Body != "本文" || a.Sound != "default" {
			t.Errorf("%s: %+v", key, a)
		}
	}
}

func TestPushPublishesFCMv1Payload(t *testing.T) {
	m := decode[fcm](t, publishedMessage(t, kaeruyo.Notification{Title: "帰るよ", Body: "本文"})["GCM"]).FcmV1Message.Message
	if m.Notification.Title != "帰るよ" || m.Notification.Body != "本文" || m.Android.Priority != "high" {
		t.Fatalf("GCM %+v", m)
	}
}

func TestPushReturnsPublishError(t *testing.T) {
	err := newGateway(&fakeSNS{failOn: "publish"}).Push(t.Context(), endpoint, kaeruyo.Notification{})
	if !errors.Is(err, errBoom) || errors.Is(err, kaeruyo.ErrEndpointDisabled) {
		t.Fatalf("got %v", err)
	}
}

func TestPushReportsDisabledEndpoint(t *testing.T) {
	f := &fakeSNS{pubErr: &types.EndpointDisabledException{Message: new("Endpoint is disabled")}}
	if err := newGateway(f).Push(t.Context(), endpoint, kaeruyo.Notification{}); !errors.Is(err, kaeruyo.ErrEndpointDisabled) {
		t.Fatalf("got %v", err)
	}
}

func TestPushRejectsTextThatIsNotUTF8(t *testing.T) {
	for _, n := range []kaeruyo.Notification{{Title: "\xff"}, {Body: "\xff"}} {
		f := &fakeSNS{}
		if err := newGateway(f).Push(t.Context(), endpoint, n); err == nil || f.pub != nil {
			t.Errorf("%+v: got %v, published %v", n, err, f.pub != nil)
		}
	}
}

type alertJSON struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}
