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

// fakeService 受け取った引数を記録し、決まった値か err を返す
type fakeService struct {
	err  error
	cred *kaeruyo.Credentials
	args []string
}

func (f *fakeService) seen(c kaeruyo.Credentials, args ...string) {
	f.cred, f.args = &c, args
}

func (f *fakeService) Register(_ context.Context, c *kaeruyo.Credentials, platform, token, name string) (kaeruyo.Registration, error) {
	f.cred, f.args = c, []string{platform, token, name}
	if c != nil {
		return kaeruyo.Registration{DeviceID: c.ID}, f.err
	}
	return kaeruyo.Registration{DeviceID: "d1", Secret: "s1"}, f.err
}

func (f *fakeService) CreateInvite(_ context.Context, c kaeruyo.Credentials) (kaeruyo.Invite, error) {
	f.seen(c)
	return kaeruyo.Invite{Code: "CODE", ExpiresAt: time.Unix(1766221800, 0)}, f.err
}

func (f *fakeService) PreviewInvite(_ context.Context, c kaeruyo.Credentials, code string) (kaeruyo.InvitePreview, error) {
	f.seen(c, code)
	return kaeruyo.InvitePreview{InviterName: "ゆうじ", Members: []string{"ゆうじ"}, ClosesGroup: true}, f.err
}

func (f *fakeService) Join(_ context.Context, c kaeruyo.Credentials, code string) ([]string, error) {
	f.seen(c, code)
	return []string{"ゆうじ", "はなこ"}, f.err
}

func (f *fakeService) Group(_ context.Context, c kaeruyo.Credentials) ([]kaeruyo.Member, error) {
	f.seen(c)
	return []kaeruyo.Member{{ID: "d0", Name: "ゆうじ", Platform: kaeruyo.IOS, Owner: true}, {ID: "d1", Name: "はなこ", Platform: kaeruyo.Android, Self: true}}, f.err
}

func (f *fakeService) Remove(_ context.Context, c kaeruyo.Credentials, id string) ([]string, error) {
	f.seen(c, id)
	return []string{"ゆうじ"}, f.err
}

func (f *fakeService) Leave(_ context.Context, c kaeruyo.Credentials) ([]string, error) {
	f.seen(c)
	return []string{"はなこ"}, f.err
}

func (f *fakeService) Send(_ context.Context, c kaeruyo.Credentials) (kaeruyo.SendResult, error) {
	f.seen(c)
	return kaeruyo.SendResult{Sent: 2, Skipped: 1}, f.err
}

var authHeaders = map[string]string{"x-device-id": "d1", "X-Device-Secret": "s1"}

func call(t *testing.T, svc *fakeService, req events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, string) {
	t.Helper()
	var logs bytes.Buffer
	h := httpapi.New(svc, slog.New(slog.NewTextHandler(&logs, nil)))
	res, err := h.Handle(t.Context(), req)
	if err != nil {
		t.Fatalf("handler must answer with a status, got %v", err)
	}
	if res.Headers["Content-Type"] != "application/json" {
		t.Fatalf("headers %v", res.Headers)
	}
	return res, logs.String()
}

func req(method, resource, body string, path map[string]string) events.APIGatewayProxyRequest {
	return events.APIGatewayProxyRequest{HTTPMethod: method, Resource: resource, Body: body, Headers: authHeaders, PathParameters: path}
}

func TestRoutes(t *testing.T) {
	cases := []struct {
		req  events.APIGatewayProxyRequest
		want string
		args []string
	}{
		{req("POST", "/devices", `{"platform":"ios","token":"0a","name":"ゆうじ"}`, nil), `{"deviceId":"d1"}`, []string{"ios", "0a", "ゆうじ"}},
		{req("POST", "/invites", "", nil), `{"code":"CODE","expiresAt":1766221800}`, nil},
		{req("GET", "/invites/{code}", "", map[string]string{"code": "ABC"}), `{"inviterName":"ゆうじ","members":["ゆうじ"],"closesGroup":true}`, []string{"ABC"}},
		{req("POST", "/invites/{code}/join", "", map[string]string{"code": "ABC"}), `{"members":["ゆうじ","はなこ"]}`, []string{"ABC"}},
		{req("GET", "/group", "", nil), `{"members":[{"id":"d0","name":"ゆうじ","platform":"ios","self":false,"owner":true},{"id":"d1","name":"はなこ","platform":"android","self":true,"owner":false}]}`, nil},
		{req("POST", "/group/members/{id}/remove", "", map[string]string{"id": "d9"}), `{"members":["ゆうじ"]}`, []string{"d9"}},
		{req("POST", "/group/leave", "", nil), `{"members":["はなこ"]}`, nil},
		{req("POST", "/notifications", "", nil), `{"sent":2,"skipped":1}`, nil},
	}
	for _, c := range cases {
		svc := &fakeService{}
		res, _ := call(t, svc, c.req)
		if res.StatusCode != 200 || res.Body != c.want {
			t.Errorf("%s %s: %d %s", c.req.HTTPMethod, c.req.Resource, res.StatusCode, res.Body)
		}
		if svc.cred == nil || *svc.cred != (kaeruyo.Credentials{ID: "d1", Secret: "s1"}) || strings.Join(svc.args, ",") != strings.Join(c.args, ",") {
			t.Errorf("%s: cred %+v args %v", c.req.Resource, svc.cred, svc.args)
		}
	}
}

func TestRegisterWithoutHeadersCreatesADevice(t *testing.T) {
	svc := &fakeService{}
	r := req("POST", "/devices", `{"platform":"ios","token":"0a","name":"x"}`, nil)
	r.Headers = map[string]string{"Content-Type": "application/json"}

	res, _ := call(t, svc, r)

	if res.Body != `{"deviceId":"d1","secret":"s1"}` || svc.cred != nil {
		t.Fatalf("%s cred %+v", res.Body, svc.cred)
	}
}

func TestRegisterWithOneHeaderPassesPartialCredentials(t *testing.T) {
	svc := &fakeService{}
	r := req("POST", "/devices", `{"platform":"ios","token":"0a","name":"x"}`, nil)
	r.Headers = map[string]string{"X-Device-Id": "d1"}

	call(t, svc, r)

	if svc.cred == nil || *svc.cred != (kaeruyo.Credentials{ID: "d1"}) {
		t.Fatalf("cred %+v", svc.cred)
	}
}

func TestUnknownRouteIs404(t *testing.T) {
	for _, r := range []events.APIGatewayProxyRequest{req("GET", "/devices", "", nil), req("POST", "/other", "", nil)} {
		if res, _ := call(t, &fakeService{}, r); res.StatusCode != 404 || res.Body != `{"error":"not found"}` {
			t.Errorf("%s %s: %d %s", r.HTTPMethod, r.Resource, res.StatusCode, res.Body)
		}
	}
}

func TestRejectsBadRegisterBodies(t *testing.T) {
	cases := []struct{ body, want string }{
		{``, `{"error":"body must be a JSON object"}`},
		{`null`, `{"error":"body must be a JSON object"}`},
		{`[1]`, `{"error":"body must be a JSON object"}`},
		{`{`, `{"error":"body must be JSON"}`},
		{"{\"platform\":\"\xff\"}", `{"error":"body must be JSON"}`},
		{`{"token":"0a","name":"x"}`, `{"error":"platform must be a string"}`},
		{`{"platform":"ios","token":1,"name":"x"}`, `{"error":"token must be a string"}`},
		{`{"platform":"ios","token":"0a"}`, `{"error":"name must be a string"}`},
		{`{"platform":"ios","token":null,"name":"x"}`, `{"error":"token must be a string"}`},
	}
	for _, c := range cases {
		res, _ := call(t, &fakeService{}, req("POST", "/devices", c.body, nil))
		if res.StatusCode != 400 || res.Body != c.want {
			t.Errorf("%q: %d %s", c.body, res.StatusCode, res.Body)
		}
	}
}

func TestMapsServiceErrorsToStatus(t *testing.T) {
	cases := []struct {
		err    error
		status int
		want   string
	}{
		{kaeruyo.Invalid("name must be 1-20 characters"), 400, `{"error":"name must be 1-20 characters"}`},
		{kaeruyo.ErrUnauthorized, 401, `{"error":"unauthorized"}`},
		{kaeruyo.ErrNotOwner, 403, `{"error":"only the owner can remove members"}`},
		{kaeruyo.ErrNotFound, 404, `{"error":"member not found"}`},
		{kaeruyo.ErrGroupFull, 409, `{"error":"group full"}`},
		{kaeruyo.ErrConflict, 409, `{"error":"conflict"}`},
		{kaeruyo.ErrInviteGone, 410, `{"error":"invite unavailable"}`},
	}
	for _, c := range cases {
		res, _ := call(t, &fakeService{err: c.err}, req("POST", "/invites/{code}/join", "", map[string]string{"code": "A"}))
		if res.StatusCode != c.status || res.Body != c.want {
			t.Errorf("%v: %d %s", c.err, res.StatusCode, res.Body)
		}
	}
}

func TestHidesUpstreamErrorButLogsIt(t *testing.T) {
	res, logs := call(t, &fakeService{err: errors.New("secret detail")}, req("POST", "/notifications", "", nil))
	if res.StatusCode != 502 || res.Body != `{"error":"upstream"}` {
		t.Errorf("%d %s", res.StatusCode, res.Body)
	}
	if !strings.Contains(logs, "secret detail") {
		t.Errorf("error not logged: %q", logs)
	}
}

func TestAnswers500WhenAValueIsNotUTF8(t *testing.T) {
	svc := &fakeService{}
	r := req("GET", "/group", "", nil)
	r.Headers = map[string]string{"x-device-id": "\xff", "x-device-secret": "s"}
	h := httpapi.New(badUTF8{svc}, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	res, _ := h.Handle(t.Context(), r)
	if res.StatusCode != 500 || res.Body != `{"error":"internal"}` {
		t.Fatalf("%d %s", res.StatusCode, res.Body)
	}
}

// badUTF8 メンバーの名前に壊れたUTF-8を返す
type badUTF8 struct{ *fakeService }

func (badUTF8) Group(context.Context, kaeruyo.Credentials) ([]kaeruyo.Member, error) {
	return []kaeruyo.Member{{Name: "\xff"}}, nil
}

func TestBodySizeLimitIs8KiB(t *testing.T) {
	body := func(n int) string {
		head := `{"platform":"ios","token":"0a","name":"x","pad":"`
		return head + strings.Repeat("x", n-len(head)-2) + `"}`
	}
	if res, _ := call(t, &fakeService{}, req("POST", "/devices", body(8192), nil)); res.StatusCode != 200 {
		t.Fatalf("8192 bytes: %d %s", res.StatusCode, res.Body)
	}
	for _, r := range []events.APIGatewayProxyRequest{req("POST", "/devices", body(8193), nil), req("POST", "/notifications", body(8193), nil)} {
		res, _ := call(t, &fakeService{}, r)
		if res.StatusCode != 400 || res.Body != `{"error":"body must be at most 8192 bytes"}` {
			t.Fatalf("%s 8193 bytes: %d %s", r.Resource, res.StatusCode, res.Body)
		}
	}
}

func TestEveryRouteReportsServiceErrors(t *testing.T) {
	routes := []events.APIGatewayProxyRequest{
		req("POST", "/devices", `{"platform":"ios","token":"0a","name":"x"}`, nil),
		req("POST", "/invites", "", nil),
		req("GET", "/invites/{code}", "", map[string]string{"code": "A"}),
		req("POST", "/invites/{code}/join", "", map[string]string{"code": "A"}),
		req("GET", "/group", "", nil),
		req("POST", "/group/members/{id}/remove", "", map[string]string{"id": "d"}),
		req("POST", "/group/leave", "", nil),
		req("POST", "/notifications", "", nil),
	}
	for _, r := range routes {
		if res, _ := call(t, &fakeService{err: kaeruyo.ErrUnauthorized}, r); res.StatusCode != 401 {
			t.Errorf("%s %s: %d %s", r.HTTPMethod, r.Resource, res.StatusCode, res.Body)
		}
	}
}
