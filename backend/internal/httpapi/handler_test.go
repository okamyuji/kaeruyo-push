package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"github.com/okamyuji/kaeruyo-push/backend/internal/httpapi"
	"github.com/okamyuji/kaeruyo-push/backend/internal/kaeruyo"
)

type fakeGateway struct {
	err     error
	badUTF8 bool
}

func (g fakeGateway) RegisterDevice(_ context.Context, p kaeruyo.Platform, token string) (string, error) {
	if g.badUTF8 {
		return "\xff", nil
	}
	return "arn:" + string(p) + ":" + token, g.err
}

func (g fakeGateway) Broadcast(_ context.Context, sender string, n kaeruyo.Notification) (string, error) {
	return "m:" + sender + ":" + n.Body, g.err
}

func (fakeGateway) OwnsEndpoint(arn string) bool { return strings.HasPrefix(arn, "arn:") }

func call(t *testing.T, gw fakeGateway, resource, body string) (events.APIGatewayProxyResponse, string) {
	t.Helper()
	var logs bytes.Buffer
	now := func() time.Time { return time.Date(2026, 12, 20, 9, 5, 0, 0, time.UTC) }
	h := httpapi.New(kaeruyo.NewService(gw, now), slog.New(slog.NewTextHandler(&logs, nil)))
	res, err := h.Handle(t.Context(), events.APIGatewayProxyRequest{Resource: resource, Body: body})
	if err != nil {
		t.Fatalf("handler must answer with a status, got %v", err)
	}
	if res.Headers["Content-Type"] != "application/json" {
		t.Fatalf("headers %v", res.Headers)
	}
	return res, logs.String()
}

func TestRoutes(t *testing.T) {
	cases := []struct {
		resource, body string
		status         int
		want           string
	}{
		{"/devices", `{"platform":"ios","token":"0a"}`, 200, `{"endpointArn":"arn:ios:0a"}`},
		{"/kaeruyo", `{"endpointArn":"arn:x","name":"ゆうじ"}`, 200, `{"messageId":"m:arn:x:ゆうじが今から帰ります（18:05）"}`},
		{"/other", `{}`, 404, `{"error":"not found"}`},
	}
	for _, c := range cases {
		res, _ := call(t, fakeGateway{}, c.resource, c.body)
		if res.StatusCode != c.status || res.Body != c.want {
			t.Errorf("%s: %d %s", c.resource, res.StatusCode, res.Body)
		}
	}
}

func TestRejectsBadBodies(t *testing.T) {
	cases := []struct{ resource, body, want string }{
		{"/devices", ``, `{"error":"body must be a JSON object"}`},
		{"/devices", `null`, `{"error":"body must be a JSON object"}`},
		{"/devices", `[1]`, `{"error":"body must be a JSON object"}`},
		{"/devices", `{`, `{"error":"body must be JSON"}`},
		{"/devices", "{\"platform\":\"\xff\"}", `{"error":"body must be JSON"}`},
		{"/devices", `{"token":"0a"}`, `{"error":"platform must be a string"}`},
		{"/devices", `{"platform":"ios","token":1}`, `{"error":"token must be a string"}`},
		{"/devices", `{"platform":"mac","token":"0a"}`, `{"error":"platform must be ios or android"}`},
		{"/kaeruyo", `{"name":"a"}`, `{"error":"endpointArn must be a string"}`},
		{"/kaeruyo", `{"endpointArn":"arn:x","name":null}`, `{"error":"name must be a string"}`},
		{"/kaeruyo", `{"endpointArn":"evil","name":"a"}`, `{"error":"endpointArn is not a kaeruyo endpoint"}`},
	}
	for _, c := range cases {
		res, _ := call(t, fakeGateway{}, c.resource, c.body)
		if res.StatusCode != 400 || res.Body != c.want {
			t.Errorf("%q: %d %s", c.body, res.StatusCode, res.Body)
		}
	}
}

func TestHidesUpstreamErrorButLogsIt(t *testing.T) {
	for _, c := range []struct{ resource, body string }{
		{"/devices", `{"platform":"ios","token":"0a"}`},
		{"/kaeruyo", `{"endpointArn":"arn:x","name":"a"}`},
	} {
		res, logs := call(t, fakeGateway{err: errors.New("secret detail")}, c.resource, c.body)
		if res.StatusCode != 502 || res.Body != `{"error":"upstream"}` {
			t.Errorf("%s: %d %s", c.resource, res.StatusCode, res.Body)
		}
		if !strings.Contains(logs, "secret detail") {
			t.Errorf("%s: error not logged: %q", c.resource, logs)
		}
	}
}

func TestAnswers500WhenUpstreamValueIsNotUTF8(t *testing.T) {
	res, _ := call(t, fakeGateway{badUTF8: true}, "/devices", `{"platform":"ios","token":"0a"}`)
	if res.StatusCode != 500 || res.Body != `{"error":"internal"}` {
		t.Fatalf("%d %s", res.StatusCode, res.Body)
	}
}

func TestBodySizeLimitIs8KiB(t *testing.T) {
	body := func(n int) string {
		head := `{"platform":"ios","token":"0a","pad":"`
		return head + strings.Repeat("x", n-len(head)-2) + `"}`
	}
	if res, _ := call(t, fakeGateway{}, "/devices", body(8192)); res.StatusCode != 200 {
		t.Fatalf("8192 bytes: %d %s", res.StatusCode, res.Body)
	}
	res, _ := call(t, fakeGateway{}, "/devices", body(8193))
	if res.StatusCode != 400 || res.Body != `{"error":"body must be at most 8192 bytes"}` {
		t.Fatalf("8193 bytes: %d %s", res.StatusCode, res.Body)
	}
}
