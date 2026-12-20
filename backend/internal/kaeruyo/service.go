package kaeruyo

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	title       = "帰るよ"
	joinedTitle = "メンバーが増えました"
	maxToken    = 4096
	maxName     = 20
	inviteTTL   = 5 * time.Minute
	// MaxMembers グループの人数の上限。参加のトランザクションの条件にも使う
	MaxMembers = 10
	// codeLength crypto/rand.Text が返すbase32の文字数
	codeLength = 26
)

var jst = time.FixedZone("JST", 9*60*60)

// Deps Serviceが使う外部の部品
type Deps struct {
	Store Store
	Push  Pusher
	Now   func() time.Time
	// NewID 推測できない128ビット以上の乱数文字列を返す。端末ID、秘密の値、グループID、招待コードに使う
	NewID func() string
	Log   *slog.Logger
}

// Service APIの各操作の入口
type Service struct{ Deps }

func NewService(d Deps) *Service { return &Service{d} }

// Registration 登録の結果。Secret は新規登録のときだけ入る
type Registration struct {
	DeviceID string
	Secret   string
}

// InvitePreview 参加の前に見せる招待の中身。ClosesGroup は参加すると自分が管理者のグループが解散するか
type InvitePreview struct {
	InviterName string
	Members     []string
	ClosesGroup bool
}

// SendResult 配信できた宛先と飛ばした宛先の数
type SendResult struct {
	Sent    int
	Skipped int
}

// Register cred が nil なら新しい端末を作り、そうでなければその端末の名前とトークンを更新する
func (s *Service) Register(ctx context.Context, cred *Credentials, platform, token, name string) (Registration, error) {
	p := Platform(platform)
	if err := validateDevice(p, token, name); err != nil {
		return Registration{}, err
	}
	if cred != nil {
		return s.update(ctx, *cred, p, token, name)
	}
	arn, err := s.Push.CreateEndpoint(ctx, p, token)
	if err != nil {
		return Registration{}, err
	}
	if err := s.evictOtherOwner(ctx, arn, ""); err != nil {
		return Registration{}, err
	}
	secret := s.NewID()
	d := Device{ID: s.NewID(), SecretHash: hash(secret), Platform: p, Name: name, EndpointARN: arn, GroupID: s.NewID()}
	if err := s.Store.CreateDevice(ctx, d); err != nil {
		return Registration{}, err
	}
	return Registration{DeviceID: d.ID, Secret: secret}, nil
}

func (s *Service) update(ctx context.Context, cred Credentials, p Platform, token, name string) (Registration, error) {
	d, err := s.auth(ctx, cred)
	if err != nil {
		return Registration{}, err
	}
	arn, err := s.Push.CreateEndpoint(ctx, p, token)
	if err != nil {
		return Registration{}, err
	}
	if err := s.evictOtherOwner(ctx, arn, d.ID); err != nil {
		return Registration{}, err
	}
	old := d.EndpointARN
	d.Platform, d.Name, d.EndpointARN = p, name, arn
	if err := s.Store.UpdateDevice(ctx, d, old); err != nil {
		return Registration{}, err
	}
	return Registration{DeviceID: d.ID}, nil
}

// evictOtherOwner 同じエンドポイントを持つ別の端末を消す。再インストールで端末IDが変わっても
// トークンが同じならSNSは同じエンドポイントを返すので、古い端末を残すと前のグループの通知が届いてしまう
func (s *Service) evictOtherOwner(ctx context.Context, arn, self string) error {
	prev, err := s.Store.DeviceByEndpoint(ctx, arn)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if prev.ID == self {
		return nil
	}
	if _, err := s.closeGroup(ctx, prev); err != nil {
		return err
	}
	return s.Store.DeleteDevice(ctx, prev)
}

// auth 空のIDや秘密の値は、照合で必ず外れるので別に弾かない
func (s *Service) auth(ctx context.Context, c Credentials) (Device, error) {
	d, err := s.Store.Device(ctx, c.ID)
	if errors.Is(err, ErrNotFound) {
		return Device{}, ErrUnauthorized
	}
	if err != nil {
		return Device{}, err
	}
	if subtle.ConstantTimeCompare([]byte(hash(c.Secret)), []byte(d.SecretHash)) != 1 {
		return Device{}, ErrUnauthorized
	}
	return d, nil
}

// CreateInvite 自分のグループへの招待を5分の期限で作る
func (s *Service) CreateInvite(ctx context.Context, cred Credentials) (Invite, error) {
	d, err := s.auth(ctx, cred)
	if err != nil {
		return Invite{}, err
	}
	inv := Invite{Code: s.NewID(), GroupID: d.GroupID, InviterID: d.ID, InviterName: d.Name, ExpiresAt: s.Now().Add(inviteTTL)}
	if err := s.Store.CreateInvite(ctx, inv); err != nil {
		return Invite{}, err
	}
	return inv, nil
}

// PreviewInvite 招待した人とグループのメンバーの名前を返す
func (s *Service) PreviewInvite(ctx context.Context, cred Credentials, code string) (InvitePreview, error) {
	d, inv, g, err := s.usableInvite(ctx, cred, code)
	if err != nil {
		return InvitePreview{}, err
	}
	own, err := s.Store.Group(ctx, d.GroupID)
	if err != nil {
		return InvitePreview{}, err
	}
	closes := own.OwnerID == d.ID && len(own.Members) > 1
	return InvitePreview{InviterName: inv.InviterName, Members: names(g.Members), ClosesGroup: closes}, nil
}

// Join 招待のグループへ移り、移った先のメンバーの名前を返す。自分が管理者のグループは先に解散する
func (s *Service) Join(ctx context.Context, cred Credentials, code string) ([]string, error) {
	d, inv, _, err := s.usableInvite(ctx, cred, code)
	if err != nil {
		return nil, err
	}
	if inv.GroupID == d.GroupID {
		return nil, Invalid("already a member")
	}
	if _, err := s.closeGroup(ctx, d); err != nil {
		return nil, err
	}
	if err := s.Store.Join(ctx, d, inv, s.Now()); err != nil {
		return nil, err
	}
	g, err := s.Store.Group(ctx, inv.GroupID)
	if err != nil {
		return nil, err
	}
	// 招待QRが他人に渡っていても、参加に気づけるように知らせる。届かなくても参加は取り消さない
	s.broadcast(ctx, g.Members, d.ID, Notification{Title: joinedTitle, Body: d.Name + "さんがグループに参加しました"})
	return names(g.Members), nil
}

// usableInvite 期限内で、招待した人がまだ招待先のグループにいる招待を返す。
// 期限はTTLの削除を待たずにここでも見る。TTLはすぐには消さないため。
// 招待した人が抜けた後の招待を通すと、管理者のいないグループに入ってしまう
func (s *Service) usableInvite(ctx context.Context, cred Credentials, code string) (Device, Invite, Group, error) {
	if !isCode(code) {
		return Device{}, Invite{}, Group{}, Invalid("invalid invite code")
	}
	d, err := s.auth(ctx, cred)
	if err != nil {
		return Device{}, Invite{}, Group{}, err
	}
	inv, err := s.Store.Invite(ctx, code)
	if errors.Is(err, ErrNotFound) {
		return Device{}, Invite{}, Group{}, ErrInviteGone
	}
	if err != nil {
		return Device{}, Invite{}, Group{}, err
	}
	if !s.Now().Before(inv.ExpiresAt) {
		return Device{}, Invite{}, Group{}, ErrInviteGone
	}
	g, err := s.Store.Group(ctx, inv.GroupID)
	if err != nil {
		return Device{}, Invite{}, Group{}, err
	}
	if !slices.ContainsFunc(g.Members, func(m Device) bool { return m.ID == inv.InviterID }) {
		return Device{}, Invite{}, Group{}, ErrInviteGone
	}
	// 参加はこの後で自分のグループを解散するので、満員で断られるならその前に断る
	if len(g.Members) >= MaxMembers {
		return Device{}, Invite{}, Group{}, ErrGroupFull
	}
	return d, inv, g, nil
}

// Group 自分のグループのメンバーを返す
func (s *Service) Group(ctx context.Context, cred Credentials) ([]Member, error) {
	d, err := s.auth(ctx, cred)
	if err != nil {
		return nil, err
	}
	g, err := s.Store.Group(ctx, d.GroupID)
	if err != nil {
		return nil, err
	}
	out := make([]Member, len(g.Members))
	for i, m := range g.Members {
		out[i] = Member{ID: m.ID, Name: m.Name, Platform: m.Platform, Self: m.ID == d.ID, Owner: m.ID == g.OwnerID}
	}
	return out, nil
}

// Remove 管理者がメンバーを外す。外された端末は自分1人のグループへ移る
func (s *Service) Remove(ctx context.Context, cred Credentials, memberID string) ([]string, error) {
	d, err := s.auth(ctx, cred)
	if err != nil {
		return nil, err
	}
	g, err := s.Store.Group(ctx, d.GroupID)
	if err != nil {
		return nil, err
	}
	if g.OwnerID != d.ID {
		return nil, ErrNotOwner
	}
	if memberID == d.ID {
		return nil, Invalid("owner cannot be removed")
	}
	i := slices.IndexFunc(g.Members, func(m Device) bool { return m.ID == memberID })
	if i == -1 {
		return nil, ErrNotFound
	}
	if err := s.Store.Leave(ctx, g.Members[i], s.NewID()); err != nil {
		return nil, err
	}
	return names(slices.Delete(g.Members, i, i+1)), nil
}

// Leave メンバーは自分1人のグループへ移る。管理者が抜けるとグループを解散する
func (s *Service) Leave(ctx context.Context, cred Credentials) ([]string, error) {
	d, err := s.auth(ctx, cred)
	if err != nil {
		return nil, err
	}
	owner, err := s.closeGroup(ctx, d)
	if err != nil {
		return nil, err
	}
	if !owner {
		if err := s.Store.Leave(ctx, d, s.NewID()); err != nil {
			return nil, err
		}
	}
	return []string{d.Name}, nil
}

// closeGroup d が管理者なら、ほかのメンバー全員をそれぞれ1人のグループへ移す。d が管理者だったかを返す
func (s *Service) closeGroup(ctx context.Context, d Device) (bool, error) {
	g, err := s.Store.Group(ctx, d.GroupID)
	if err != nil {
		return false, err
	}
	if g.OwnerID != d.ID {
		return false, nil
	}
	for _, m := range g.Members {
		if m.ID == d.ID {
			continue
		}
		if err := s.Store.Leave(ctx, m, s.NewID()); err != nil {
			return true, err
		}
	}
	return true, nil
}

// Send 同じグループの自分以外へ「帰るよ」を届ける。全宛先が誤りで終わったときだけ失敗にする
func (s *Service) Send(ctx context.Context, cred Credentials) (SendResult, error) {
	d, err := s.auth(ctx, cred)
	if err != nil {
		return SendResult{}, err
	}
	g, err := s.Store.Group(ctx, d.GroupID)
	if err != nil {
		return SendResult{}, err
	}
	n := Notification{Title: title, Body: fmt.Sprintf("%sが今から帰ります（%s）", d.Name, s.Now().In(jst).Format("15:04"))}
	r, errs := s.broadcast(ctx, g.Members, d.ID, n)
	// errors.Join は誤りがなければ nil を返す
	if err := errors.Join(errs...); err != nil && r.Sent == 0 && len(errs) == r.Skipped {
		return SendResult{}, err
	}
	return r, nil
}

// broadcast except 以外のメンバーへ届ける。無効なエンドポイントは数えるだけで、誤りには入れない
func (s *Service) broadcast(ctx context.Context, members []Device, except string, n Notification) (SendResult, []error) {
	var r SendResult
	var errs []error
	for _, m := range members {
		if m.ID == except {
			continue
		}
		err := s.Push.Push(ctx, m.EndpointARN, n)
		if err == nil {
			r.Sent++
			continue
		}
		r.Skipped++
		if !errors.Is(err, ErrEndpointDisabled) {
			s.Log.Warn("push failed", "device", m.ID, "err", err)
			errs = append(errs, err)
		}
	}
	return r, errs
}

func validateDevice(p Platform, token, name string) error {
	if p != IOS && p != IOSProduction && p != Android {
		return Invalid("platform must be ios, ios-production or android")
	}
	if len(token) < 1 || len(token) > maxToken {
		return Invalid(fmt.Sprintf("token must be 1-%d characters", maxToken))
	}
	if p != Android && !isHex(token) {
		return Invalid("ios token must be hex")
	}
	if n := utf8.RuneCountInString(name); n < 1 || n > maxName {
		return Invalid(fmt.Sprintf("name must be 1-%d characters", maxName))
	}
	if strings.TrimFunc(name, unicode.IsSpace) == "" {
		return Invalid("name must not be blank")
	}
	// 名前は相手の通知とメンバー一覧にそのまま出るので、改行と表示の向きを変える文字で見た目を偽らせない
	if strings.ContainsFunc(name, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Bidi_Control, unicode.Zl, unicode.Zp)
	}) {
		return Invalid("name must not contain control characters")
	}
	return nil
}

func names(ds []Device) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.Name
	}
	return out
}

func hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func isHex(s string) bool {
	return strings.Trim(s, "0123456789abcdefABCDEF") == ""
}

func isCode(s string) bool {
	return len(s) == codeLength && strings.Trim(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}
