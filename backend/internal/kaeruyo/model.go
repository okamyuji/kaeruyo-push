// Package kaeruyo 端末の登録、グループへの招待と参加、「帰るよ」通知の配信
package kaeruyo

import (
	"context"
	"errors"
	"time"
)

// Platform 通知を受ける端末のOS
type Platform string

const (
	IOS Platform = "ios"
	// IOSProduction TestFlightとストアのビルド。APNsの本番の経路で届ける
	IOSProduction Platform = "ios-production"
	Android       Platform = "android"
)

// Device 登録済みの端末
type Device struct {
	ID          string
	SecretHash  string
	Platform    Platform
	Name        string
	EndpointARN string
	GroupID     string
}

// Invite 使い捨ての招待
type Invite struct {
	Code        string
	GroupID     string
	InviterID   string
	InviterName string
	ExpiresAt   time.Time
}

// Credentials 端末IDと秘密の値
type Credentials struct {
	ID     string
	Secret string
}

// Group グループと、そのメンバーの端末
type Group struct {
	ID      string
	OwnerID string
	Members []Device
}

// Member グループのメンバーとして見せる情報
type Member struct {
	ID       string
	Name     string
	Platform Platform
	Self     bool
	Owner    bool
}

// Notification 端末に表示する通知
type Notification struct {
	Title string
	Body  string
}

// Store 端末、グループ、招待の保存先
type Store interface {
	Device(ctx context.Context, id string) (Device, error)
	DeviceByEndpoint(ctx context.Context, endpointARN string) (Device, error)
	// CreateDevice 端末と、その端末が管理者のグループと、エンドポイントの索引を書く
	CreateDevice(ctx context.Context, d Device) error
	UpdateDevice(ctx context.Context, d Device, oldEndpointARN string) error
	// DeleteDevice 端末を消し、グループから外す
	DeleteDevice(ctx context.Context, d Device) error
	Group(ctx context.Context, groupID string) (Group, error)
	CreateInvite(ctx context.Context, inv Invite) error
	Invite(ctx context.Context, code string) (Invite, error)
	// Join 招待を消し、前のグループから招待のグループへ移す。全体を1回で行う
	Join(ctx context.Context, d Device, inv Invite, now time.Time) error
	// Leave 端末を今のグループから外し、その端末が管理者の新しいグループへ1人で移す
	Leave(ctx context.Context, d Device, newGroupID string) error
}

// Pusher 端末へ通知を届ける外部サービス
type Pusher interface {
	CreateEndpoint(ctx context.Context, p Platform, token string) (endpointARN string, err error)
	Push(ctx context.Context, endpointARN string, n Notification) error
}

var (
	ErrNotFound         = errors.New("not found")
	ErrUnauthorized     = errors.New("unauthorized")
	ErrInviteGone       = errors.New("invite unavailable")
	ErrGroupFull        = errors.New("group full")
	ErrConflict         = errors.New("conflict")
	ErrNotOwner         = errors.New("only the owner can remove members")
	ErrEndpointDisabled = errors.New("endpoint disabled")
)

// ValidationError 利用者の入力の誤り
type ValidationError struct{ msg string }

func (e *ValidationError) Error() string { return e.msg }

// Invalid 利用者の入力の誤りを作る
func Invalid(msg string) error {
	return &ValidationError{msg: msg}
}
