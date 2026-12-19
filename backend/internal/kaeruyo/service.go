// Package kaeruyo 端末登録と「帰るよ」通知の入力検証と文面組み立て
package kaeruyo

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	title    = "帰るよ"
	maxToken = 4096
	maxName  = 20
)

var jst = time.FixedZone("JST", 9*60*60)

// Platform 通知を受ける端末のOS
type Platform string

const (
	IOS     Platform = "ios"
	Android Platform = "android"
)

// Notification 端末に表示する通知
type Notification struct {
	Title string
	Body  string
}

// Gateway 端末の登録と全端末への配信を行う外部サービス
type Gateway interface {
	RegisterDevice(ctx context.Context, p Platform, token string) (endpointARN string, err error)
	Broadcast(ctx context.Context, senderARN string, n Notification) (messageID string, err error)
	OwnsEndpoint(arn string) bool
}

// ValidationError 利用者の入力の誤り
type ValidationError struct{ msg string }

func (e *ValidationError) Error() string { return e.msg }

// Invalid 利用者の入力の誤りを作る
func Invalid(format string, args ...any) error {
	return &ValidationError{msg: fmt.Sprintf(format, args...)}
}

// Service 登録と送信の入口
type Service struct {
	gw  Gateway
	now func() time.Time
}

func NewService(gw Gateway, now func() time.Time) *Service {
	return &Service{gw: gw, now: now}
}

// Register 端末トークンを登録し、送信者IDとして使うエンドポイントARNを返す
func (s *Service) Register(ctx context.Context, platform, token string) (string, error) {
	p := Platform(platform)
	if p != IOS && p != Android {
		return "", Invalid("platform must be ios or android")
	}
	if len(token) < 1 || len(token) > maxToken {
		return "", Invalid("token must be 1-%d characters", maxToken)
	}
	if p == IOS && !isHex(token) {
		return "", Invalid("ios token must be hex")
	}
	return s.gw.RegisterDevice(ctx, p, token)
}

// Send 送信者以外の全端末へ「帰るよ」を配信する
func (s *Service) Send(ctx context.Context, senderARN, name string) (string, error) {
	if !s.gw.OwnsEndpoint(senderARN) {
		return "", Invalid("endpointArn is not a kaeruyo endpoint")
	}
	if n := utf8.RuneCountInString(name); n < 1 || n > maxName {
		return "", Invalid("name must be 1-%d characters", maxName)
	}
	body := fmt.Sprintf("%sが今から帰ります（%s）", name, s.now().In(jst).Format("15:04"))
	return s.gw.Broadcast(ctx, senderARN, Notification{Title: title, Body: body})
}

func isHex(s string) bool {
	return strings.Trim(s, "0123456789abcdefABCDEF") == ""
}
