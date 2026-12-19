// Package httpapi API GatewayのプロキシイベントをServiceの呼び出しとHTTP応答に変換する
package httpapi

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"

	"github.com/aws/aws-lambda-go/events"

	"github.com/okamyuji/kaeruyo-push/backend/internal/kaeruyo"
)

type Handler struct {
	svc *kaeruyo.Service
	log *slog.Logger
}

func New(svc *kaeruyo.Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Handle 失敗も含めて必ずHTTP応答を返す。errorを返すとAPI Gatewayは中身のない502にしてしまうため
func (h *Handler) Handle(ctx context.Context, req events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
	switch req.Resource {
	case "/devices":
		return h.answer(h.register(ctx, req.Body)), nil
	case "/kaeruyo":
		return h.answer(h.send(ctx, req.Body)), nil
	}
	return response(404, map[string]string{"error": "not found"}), nil
}

func (h *Handler) register(ctx context.Context, raw string) (map[string]string, error) {
	f, err := fields(raw, "platform", "token")
	if err != nil {
		return nil, err
	}
	arn, err := h.svc.Register(ctx, f[0], f[1])
	return map[string]string{"endpointArn": arn}, err
}

func (h *Handler) send(ctx context.Context, raw string) (map[string]string, error) {
	f, err := fields(raw, "endpointArn", "name")
	if err != nil {
		return nil, err
	}
	id, err := h.svc.Send(ctx, f[0], f[1])
	return map[string]string{"messageId": id}, err
}

func (h *Handler) answer(body map[string]string, err error) events.APIGatewayProxyResponse {
	if verr, ok := errors.AsType[*kaeruyo.ValidationError](err); ok {
		return response(400, map[string]string{"error": verr.Error()})
	}
	if err != nil {
		h.log.Error("upstream call failed", "err", err)
		return response(502, map[string]string{"error": "upstream"})
	}
	return response(200, body)
}

// maxBody 正しい要求は1KiBに収まる。大きな配列を展開すると128MBのLambdaのメモリを使い切るため、展開の前に断る
const maxBody = 8192

// fields 本文のJSONオブジェクトから文字列の項目を順に取り出す
func fields(raw string, keys ...string) ([]string, error) {
	if len(raw) > maxBody {
		return nil, kaeruyo.Invalid("body must be at most %d bytes", maxBody)
	}
	var v any
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			return nil, kaeruyo.Invalid("body must be JSON")
		}
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, kaeruyo.Invalid("body must be a JSON object")
	}
	out := make([]string, len(keys))
	for i, k := range keys {
		s, ok := obj[k].(string)
		if !ok {
			return nil, kaeruyo.Invalid("%s must be a string", k)
		}
		out[i] = s
	}
	return out, nil
}

func response(status int, body map[string]string) events.APIGatewayProxyResponse {
	b, err := json.Marshal(body)
	if err != nil {
		// json/v2 rejects invalid UTF-8, which can only come from an upstream value.
		status, b = 500, []byte(`{"error":"internal"}`)
	}
	return events.APIGatewayProxyResponse{
		StatusCode: status,
		Headers:    map[string]string{"Content-Type": "application/json"},
		Body:       string(b),
	}
}
