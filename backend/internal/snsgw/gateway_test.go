package snsgw_test

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/sns"

	"github.com/okamyuji/kaeruyo-push/backend/internal/kaeruyo"
	"github.com/okamyuji/kaeruyo-push/backend/internal/snsgw"
)

const (
	topic      = "arn:aws:sns:ap-northeast-1:123:kaeruyo"
	iosApp     = "arn:aws:sns:ap-northeast-1:123:app/APNS/kaeruyo-ios"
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
	sub     *sns.SubscribeInput
	pub     *sns.PublishInput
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

func (f *fakeSNS) Subscribe(_ context.Context, in *sns.SubscribeInput, _ ...func(*sns.Options)) (*sns.SubscribeOutput, error) {
	f.sub = in
	return &sns.SubscribeOutput{}, f.step("subscribe")
}

func (f *fakeSNS) Publish(_ context.Context, in *sns.PublishInput, _ ...func(*sns.Options)) (*sns.PublishOutput, error) {
	f.pub = in
	return &sns.PublishOutput{MessageId: new("m-1")}, f.step("publish")
}

func newGateway(f *fakeSNS) *snsgw.Gateway {
	return snsgw.New(f, topic, iosApp, androidApp)
}

type subscription struct {
	topic, protocol, endpoint, filter, scope string
	returnARN                                bool
}

func TestRegisterDeviceSubscribesWithFilterExcludingItself(t *testing.T) {
	f := &fakeSNS{enabled: "true"}

	arn, err := newGateway(f).RegisterDevice(t.Context(), kaeruyo.IOS, "0aff")

	if err != nil || arn != endpoint {
		t.Fatalf("got %q, %v", arn, err)
	}
	if *f.create.PlatformApplicationArn != iosApp || *f.create.Token != "0aff" {
		t.Fatalf("create %+v", f.create)
	}
	if f.set != nil {
		t.Fatal("enabled endpoint must not be re-enabled")
	}
	s := f.sub
	got := subscription{*s.TopicArn, *s.Protocol, *s.Endpoint, s.Attributes["FilterPolicy"], s.Attributes["FilterPolicyScope"], s.ReturnSubscriptionArn}
	want := subscription{topic, "application", endpoint, `{"sender":[{"anything-but":"` + endpoint + `"}]}`, "MessageAttributes", true}
	if got != want {
		t.Fatalf("subscribe\n got %+v\nwant %+v", got, want)
	}
}

func TestRegisterDeviceUsesAndroidApplication(t *testing.T) {
	f := &fakeSNS{enabled: "true"}
	if _, err := newGateway(f).RegisterDevice(t.Context(), kaeruyo.Android, "tok"); err != nil {
		t.Fatal(err)
	}
	if *f.create.PlatformApplicationArn != androidApp {
		t.Fatalf("got %s", *f.create.PlatformApplicationArn)
	}
}

func TestRegisterDeviceReEnablesDisabledEndpoint(t *testing.T) {
	f := &fakeSNS{enabled: "false"}
	if _, err := newGateway(f).RegisterDevice(t.Context(), kaeruyo.IOS, "0aff"); err != nil {
		t.Fatal(err)
	}
	if f.set == nil || *f.set.EndpointArn != endpoint || f.set.Attributes["Enabled"] != "true" {
		t.Fatalf("set %+v", f.set)
	}
}

func TestRegisterDeviceStopsAtFirstFailure(t *testing.T) {
	for _, step := range []string{"create", "get", "set", "subscribe"} {
		f := &fakeSNS{enabled: "false", failOn: step}
		_, err := newGateway(f).RegisterDevice(t.Context(), kaeruyo.IOS, "0aff")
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

func decode[T any](t *testing.T, s string) T {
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
	id, err := newGateway(f).Broadcast(t.Context(), endpoint, n)
	if err != nil || id != "m-1" {
		t.Fatalf("got %q, %v", id, err)
	}
	p, a := f.pub, f.pub.MessageAttributes["sender"]
	if *p.TopicArn != topic || *p.MessageStructure != "json" || *a.DataType != "String" || *a.StringValue != endpoint {
		t.Fatalf("publish %+v sender %+v", p, a)
	}
	return decode[map[string]string](t, *p.Message)
}

func TestBroadcastPublishesAPNsPayload(t *testing.T) {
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

func TestBroadcastPublishesFCMv1Payload(t *testing.T) {
	m := decode[fcm](t, publishedMessage(t, kaeruyo.Notification{Title: "帰るよ", Body: "本文"})["GCM"]).FcmV1Message.Message
	if m.Notification.Title != "帰るよ" || m.Notification.Body != "本文" || m.Android.Priority != "high" {
		t.Fatalf("GCM %+v", m)
	}
}

func TestBroadcastReturnsPublishError(t *testing.T) {
	_, err := newGateway(&fakeSNS{failOn: "publish"}).Broadcast(t.Context(), endpoint, kaeruyo.Notification{})
	if !errors.Is(err, errBoom) {
		t.Fatalf("got %v", err)
	}
}

func TestRegisterDeviceRejectsEndpointARNThatIsNotUTF8(t *testing.T) {
	f := &fakeSNS{arn: "\xff", enabled: "true"}
	if _, err := newGateway(f).RegisterDevice(t.Context(), kaeruyo.IOS, "0aff"); err == nil || f.sub != nil {
		t.Fatalf("got %v, subscribed %v", err, f.sub != nil)
	}
}

func TestBroadcastRejectsTextThatIsNotUTF8(t *testing.T) {
	for _, n := range []kaeruyo.Notification{{Title: "\xff"}, {Body: "\xff"}} {
		f := &fakeSNS{}
		if _, err := newGateway(f).Broadcast(t.Context(), endpoint, n); err == nil || f.pub != nil {
			t.Errorf("%+v: got %v, published %v", n, err, f.pub != nil)
		}
	}
}

func TestOwnsEndpoint(t *testing.T) {
	gw := newGateway(&fakeSNS{})
	cases := map[string]bool{
		endpoint: true,
		"arn:aws:sns:ap-northeast-1:123:endpoint/GCM/kaeruyo-android/e2": true,
		"arn:aws:sns:ap-northeast-1:123:endpoint/APNS/kaeruyo-ios/":      false,
		"arn:aws:sns:ap-northeast-1:123:endpoint/APNS/kaeruyo-ios":       false,
		"arn:aws:sns:ap-northeast-1:999:endpoint/APNS/kaeruyo-ios/e1":    false,
		"arn:aws:sns:ap-northeast-1:123:endpoint/APNS/kaeruyo-iosX/e1":   false,
		"x" + endpoint: false,
	}
	for arn, want := range cases {
		if got := gw.OwnsEndpoint(arn); got != want {
			t.Errorf("%s: got %v", arn, got)
		}
	}
}

type alertJSON struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}
