// Package httpapi API GatewayのプロキシイベントをServiceの呼び出しとHTTP応答に変換する
package httpapi

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/aws/aws-lambda-go/events"

	"github.com/okamyuji/kaeruyo-push/backend/internal/kaeruyo"
)

// Service HTTPから呼ぶ kaeruyo.Service の操作
type Service interface {
	Register(ctx context.Context, cred *kaeruyo.Credentials, platform, token, name string) (kaeruyo.Registration, error)
	CreateInvite(ctx context.Context, cred kaeruyo.Credentials) (kaeruyo.Invite, error)
	PreviewInvite(ctx context.Context, cred kaeruyo.Credentials, code string) (kaeruyo.InvitePreview, error)
	Join(ctx context.Context, cred kaeruyo.Credentials, code string) ([]string, error)
	Group(ctx context.Context, cred kaeruyo.Credentials) ([]kaeruyo.Member, error)
	Remove(ctx context.Context, cred kaeruyo.Credentials, memberID string) ([]string, error)
	Leave(ctx context.Context, cred kaeruyo.Credentials) ([]string, error)
	Send(ctx context.Context, cred kaeruyo.Credentials) (kaeruyo.SendResult, error)
}

type Handler struct {
	svc    Service
	log    *slog.Logger
	routes map[string]route
}

type (
	request  = events.APIGatewayProxyRequest
	response = events.APIGatewayProxyResponse
	route    func(ctx context.Context, req request, cred kaeruyo.Credentials) response
)

func New(svc Service, log *slog.Logger) *Handler {
	h := &Handler{svc: svc, log: log}
	h.routes = map[string]route{
		"POST /devices":                   h.register,
		"POST /invites":                   h.createInvite,
		"GET /invites/{code}":             h.previewInvite,
		"POST /invites/{code}/join":       h.join,
		"GET /group":                      h.group,
		"POST /group/members/{id}/remove": h.remove,
		"POST /group/leave":               h.leave,
		"POST /notifications":             h.send,
	}
	return h
}

// maxBody 正しい要求は1KiBに収まる。大きな配列を展開すると128MBのLambdaのメモリを使い切るため、展開の前に断る
const maxBody = 8192

// Handle 失敗も含めて必ずHTTP応答を返す。errorを返すとAPI Gatewayは中身のない502にしてしまうため
func (h *Handler) Handle(ctx context.Context, req request) (response, error) {
	r, ok := h.routes[req.HTTPMethod+" "+req.Resource]
	if !ok {
		return failure(404, "not found"), nil
	}
	if len(req.Body) > maxBody {
		return failure(400, fmt.Sprintf("body must be at most %d bytes", maxBody)), nil
	}
	return r(ctx, req, credentials(req.Headers)), nil
}

type errorBody struct {
	Error string `json:"error"`
}

type registerBody struct {
	DeviceID string `json:"deviceId"`
	Secret   string `json:"secret,omitzero"`
}

type inviteBody struct {
	Code      string `json:"code"`
	ExpiresAt int64  `json:"expiresAt"`
}

type previewBody struct {
	InviterName string   `json:"inviterName"`
	Members     []string `json:"members"`
	ClosesGroup bool     `json:"closesGroup"`
}

type membersBody struct {
	Members []string `json:"members"`
}

type memberBody struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Self     bool   `json:"self"`
	Owner    bool   `json:"owner"`
}

type groupBody struct {
	Members []memberBody `json:"members"`
}

type sendBody struct {
	Sent    int `json:"sent"`
	Skipped int `json:"skipped"`
}

func (h *Handler) register(ctx context.Context, req request, cred kaeruyo.Credentials) response {
	f, err := fields(req.Body, "platform", "token", "name")
	if err != nil {
		return h.fail(err)
	}
	var c *kaeruyo.Credentials
	if cred != (kaeruyo.Credentials{}) {
		c = &cred
	}
	r, err := h.svc.Register(ctx, c, f[0], f[1], f[2])
	if err != nil {
		return h.fail(err)
	}
	return ok(json.Marshal(registerBody{r.DeviceID, r.Secret}))
}

func (h *Handler) createInvite(ctx context.Context, _ request, cred kaeruyo.Credentials) response {
	inv, err := h.svc.CreateInvite(ctx, cred)
	if err != nil {
		return h.fail(err)
	}
	return ok(json.Marshal(inviteBody{inv.Code, inv.ExpiresAt.Unix()}))
}

func (h *Handler) previewInvite(ctx context.Context, req request, cred kaeruyo.Credentials) response {
	p, err := h.svc.PreviewInvite(ctx, cred, req.PathParameters["code"])
	if err != nil {
		return h.fail(err)
	}
	return ok(json.Marshal(previewBody{p.InviterName, p.Members, p.ClosesGroup}))
}

func (h *Handler) join(ctx context.Context, req request, cred kaeruyo.Credentials) response {
	return h.members(h.svc.Join(ctx, cred, req.PathParameters["code"]))
}

func (h *Handler) remove(ctx context.Context, req request, cred kaeruyo.Credentials) response {
	return h.members(h.svc.Remove(ctx, cred, req.PathParameters["id"]))
}

func (h *Handler) leave(ctx context.Context, _ request, cred kaeruyo.Credentials) response {
	return h.members(h.svc.Leave(ctx, cred))
}

func (h *Handler) members(names []string, err error) response {
	if err != nil {
		return h.fail(err)
	}
	return ok(json.Marshal(membersBody{names}))
}

func (h *Handler) group(ctx context.Context, _ request, cred kaeruyo.Credentials) response {
	ms, err := h.svc.Group(ctx, cred)
	if err != nil {
		return h.fail(err)
	}
	out := make([]memberBody, len(ms))
	for i, m := range ms {
		out[i] = memberBody{m.ID, m.Name, string(m.Platform), m.Self, m.Owner}
	}
	return ok(json.Marshal(groupBody{out}))
}

func (h *Handler) send(ctx context.Context, _ request, cred kaeruyo.Credentials) response {
	r, err := h.svc.Send(ctx, cred)
	if err != nil {
		return h.fail(err)
	}
	return ok(json.Marshal(sendBody{r.Sent, r.Skipped}))
}

// statuses 利用者に見せてよい誤りと、その状態コード
var statuses = []struct {
	err    error
	status int
	msg    string
}{
	{kaeruyo.ErrUnauthorized, 401, "unauthorized"},
	{kaeruyo.ErrNotOwner, 403, "only the owner can remove members"},
	{kaeruyo.ErrNotFound, 404, "member not found"},
	{kaeruyo.ErrGroupFull, 409, "group full"},
	{kaeruyo.ErrConflict, 409, "conflict"},
	{kaeruyo.ErrInviteGone, 410, "invite unavailable"},
}

func (h *Handler) fail(err error) response {
	if verr, ok := errors.AsType[*kaeruyo.ValidationError](err); ok {
		return failure(400, verr.Error())
	}
	for _, s := range statuses {
		if errors.Is(err, s.err) {
			return failure(s.status, s.msg)
		}
	}
	h.log.Error("upstream call failed", "err", err)
	return failure(502, "upstream")
}

// credentials ヘッダー名の大文字小文字は経路で変わるため、区別せずに探す
func credentials(headers map[string]string) kaeruyo.Credentials {
	var c kaeruyo.Credentials
	for k, v := range headers {
		switch strings.ToLower(k) {
		case "x-device-id":
			c.ID = v
		case "x-device-secret":
			c.Secret = v
		}
	}
	return c
}

// fields 本文のJSONオブジェクトから文字列の項目を順に取り出す
func fields(raw string, keys ...string) ([]string, error) {
	var obj map[string]jsontext.Value
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		if _, ok := errors.AsType[*json.SemanticError](err); ok || raw == "" {
			return nil, kaeruyo.Invalid("body must be a JSON object")
		}
		return nil, kaeruyo.Invalid("body must be JSON")
	}
	if obj == nil {
		return nil, kaeruyo.Invalid("body must be a JSON object")
	}
	out := make([]string, len(keys))
	for i, k := range keys {
		// 項目がないときも Kind は文字列にならないので、ここで弾ける
		if v := obj[k]; v.Kind() != '"' || json.Unmarshal(v, &out[i]) != nil {
			return nil, kaeruyo.Invalid(k + " must be a string")
		}
	}
	return out, nil
}

func ok(b []byte, err error) response { return encoded(200, b, err) }

func failure(status int, msg string) response {
	b, err := json.Marshal(errorBody{msg})
	return encoded(status, b, err)
}

// encoded json/v2 は壊れたUTF-8を拒む。保存済みの値か上流の値から来たときだけ500にする
func encoded(status int, b []byte, err error) response {
	if err != nil {
		status, b = 500, []byte(`{"error":"internal"}`)
	}
	return response{StatusCode: status, Headers: map[string]string{"Content-Type": "application/json"}, Body: string(b)}
}
