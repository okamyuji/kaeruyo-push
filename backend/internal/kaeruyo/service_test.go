package kaeruyo_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/okamyuji/kaeruyo-push/backend/internal/kaeruyo"
)

const ownedARN = "arn:owned/1"

type fakeGateway struct {
	registered []string
	sender     string
	sent       kaeruyo.Notification
	err        error
}

func (g *fakeGateway) RegisterDevice(_ context.Context, p kaeruyo.Platform, token string) (string, error) {
	g.registered = append(g.registered, string(p)+":"+token)
	return "arn:" + string(p), g.err
}

func (g *fakeGateway) Broadcast(_ context.Context, sender string, n kaeruyo.Notification) (string, error) {
	g.sender, g.sent = sender, n
	return "m-1", g.err
}

func (g *fakeGateway) OwnsEndpoint(arn string) bool { return arn == ownedARN }

func fixedClock(t time.Time) func() time.Time { return func() time.Time { return t } }

var at0905UTC = time.Date(2026, 12, 20, 9, 5, 0, 0, time.UTC)

func validationMessage(t *testing.T, err error) string {
	t.Helper()
	verr, ok := errors.AsType[*kaeruyo.ValidationError](err)
	if !ok {
		t.Fatalf("want ValidationError, got %v", err)
	}
	return verr.Error()
}

func TestRegisterPassesPlatformAndTokenToGateway(t *testing.T) {
	gw := &fakeGateway{}
	svc := kaeruyo.NewService(gw, fixedClock(at0905UTC))

	arn, err := svc.Register(t.Context(), "ios", "0aFF")

	if err != nil || arn != "arn:ios" {
		t.Fatalf("got %q, %v", arn, err)
	}
	if len(gw.registered) != 1 || gw.registered[0] != "ios:0aFF" {
		t.Fatalf("registered %v", gw.registered)
	}
}

func TestRegisterAcceptsTokenLengthBoundaries(t *testing.T) {
	for _, n := range []int{1, 4096} {
		svc := kaeruyo.NewService(&fakeGateway{}, fixedClock(at0905UTC))
		if _, err := svc.Register(t.Context(), "android", strings.Repeat("a", n)); err != nil {
			t.Errorf("length %d: %v", n, err)
		}
	}
}

func TestRegisterAcceptsFCMTokenWithNonHexCharacters(t *testing.T) {
	gw := &fakeGateway{}
	if _, err := kaeruyo.NewService(gw, fixedClock(at0905UTC)).Register(t.Context(), "android", "fcm:Tok_en-1"); err != nil {
		t.Fatal(err)
	}
	if gw.registered[0] != "android:fcm:Tok_en-1" {
		t.Fatalf("registered %v", gw.registered)
	}
}

func TestRegisterRejectsInvalidInput(t *testing.T) {
	cases := []struct{ platform, token, want string }{
		{"ios", strings.Repeat("xyz", 22), "ios token must be hex"},
		{"ios", strings.Repeat("0AFF", 16) + " ", "ios token must be hex"},
		{"windows", "0aff", "platform must be ios or android"},
		{"ios", "", "token must be 1-4096 characters"},
		{"android", strings.Repeat("a", 4097), "token must be 1-4096 characters"},
	}
	for _, c := range cases {
		gw := &fakeGateway{}
		_, err := kaeruyo.NewService(gw, fixedClock(at0905UTC)).Register(t.Context(), c.platform, c.token)
		if got := validationMessage(t, err); got != c.want {
			t.Errorf("%q/%q: got %q want %q", c.platform, c.token, got, c.want)
		}
		if len(gw.registered) != 0 {
			t.Errorf("gateway called for invalid input %q", c.token)
		}
	}
}

func TestRegisterReturnsGatewayError(t *testing.T) {
	boom := errors.New("boom")
	_, err := kaeruyo.NewService(&fakeGateway{err: boom}, fixedClock(at0905UTC)).Register(t.Context(), "ios", "0a")
	if !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
}

func TestSendBroadcastsJSTMessageFromSender(t *testing.T) {
	gw := &fakeGateway{}
	id, err := kaeruyo.NewService(gw, fixedClock(at0905UTC)).Send(t.Context(), ownedARN, "ゆうじ")

	if err != nil || id != "m-1" {
		t.Fatalf("got %q, %v", id, err)
	}
	want := kaeruyo.Notification{Title: "帰るよ", Body: "ゆうじが今から帰ります（18:05）"}
	if gw.sender != ownedARN || gw.sent != want {
		t.Fatalf("sender %q sent %+v", gw.sender, gw.sent)
	}
}

func TestSendFormatsTimeInJSTAcrossMidnight(t *testing.T) {
	gw := &fakeGateway{}
	_, _ = kaeruyo.NewService(gw, fixedClock(time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC))).Send(t.Context(), ownedARN, "a")
	if gw.sent.Body != "aが今から帰ります（00:00）" {
		t.Fatalf("got %q", gw.sent.Body)
	}
}

func TestSendRejectsEndpointNotOwnedByGateway(t *testing.T) {
	gw := &fakeGateway{}
	_, err := kaeruyo.NewService(gw, fixedClock(at0905UTC)).Send(t.Context(), "arn:other", "a")
	if got := validationMessage(t, err); got != "endpointArn is not a kaeruyo endpoint" {
		t.Fatalf("got %q", got)
	}
	if gw.sender != "" {
		t.Fatal("gateway called for foreign endpoint")
	}
}

func TestSendNameBoundaries(t *testing.T) {
	for _, name := range []string{strings.Repeat("a", 20), strings.Repeat("😀", 20)} {
		if _, err := kaeruyo.NewService(&fakeGateway{}, fixedClock(at0905UTC)).Send(t.Context(), ownedARN, name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, name := range []string{"", strings.Repeat("a", 21), strings.Repeat("😀", 21)} {
		gw := &fakeGateway{}
		_, err := kaeruyo.NewService(gw, fixedClock(at0905UTC)).Send(t.Context(), ownedARN, name)
		if got := validationMessage(t, err); got != "name must be 1-20 characters" {
			t.Errorf("%q: got %q", name, got)
		}
		if gw.sender != "" {
			t.Errorf("gateway called for name %q", name)
		}
	}
}

func TestSendReturnsGatewayError(t *testing.T) {
	boom := errors.New("boom")
	_, err := kaeruyo.NewService(&fakeGateway{err: boom}, fixedClock(at0905UTC)).Send(t.Context(), ownedARN, "a")
	if !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
}
