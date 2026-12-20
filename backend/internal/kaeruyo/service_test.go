package kaeruyo_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/okamyuji/kaeruyo-push/backend/internal/kaeruyo"
)

var at0905UTC = time.Date(2026, 12, 20, 9, 5, 0, 0, time.UTC)

const validCode = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"

// fakePusher トークンごとに決まったARNを返し、送った宛先を記録する
type fakePusher struct {
	pushed    []string
	body      string
	createErr error
	pushErr   map[string]error
}

func (p *fakePusher) CreateEndpoint(_ context.Context, pf kaeruyo.Platform, token string) (string, error) {
	return "arn:" + string(pf) + ":" + token, p.createErr
}

func (p *fakePusher) Push(_ context.Context, arn string, n kaeruyo.Notification) error {
	if err := p.pushErr[arn]; err != nil {
		return err
	}
	p.pushed = append(p.pushed, arn)
	p.body = n.Body
	return nil
}

// fakeStore Storeの約束を地図で再現する。err を入れると全操作がそれを返す
type fakeStore struct {
	devices   map[string]kaeruyo.Device
	groups    map[string]*fakeGroup
	invites   map[string]kaeruyo.Invite
	endpoints map[string]string
	err       error
	joinErr   error
	deleted   []string
}

type fakeGroup struct {
	owner   string
	members []string
}

func (g *fakeGroup) remove(id string) {
	g.members = slices.DeleteFunc(g.members, func(m string) bool { return m == id })
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		devices:   map[string]kaeruyo.Device{},
		groups:    map[string]*fakeGroup{},
		invites:   map[string]kaeruyo.Invite{},
		endpoints: map[string]string{},
	}
}

func (s *fakeStore) Device(_ context.Context, id string) (kaeruyo.Device, error) {
	d, ok := s.devices[id]
	if s.err != nil {
		return d, s.err
	}
	if !ok {
		return d, kaeruyo.ErrNotFound
	}
	return d, nil
}

func (s *fakeStore) DeviceByEndpoint(ctx context.Context, arn string) (kaeruyo.Device, error) {
	id, ok := s.endpoints[arn]
	if !ok && s.err == nil {
		return kaeruyo.Device{}, kaeruyo.ErrNotFound
	}
	return s.Device(ctx, id)
}

func (s *fakeStore) CreateDevice(_ context.Context, d kaeruyo.Device) error {
	if s.err != nil {
		return s.err
	}
	s.devices[d.ID] = d
	s.groups[d.GroupID] = &fakeGroup{owner: d.ID, members: []string{d.ID}}
	s.endpoints[d.EndpointARN] = d.ID
	return nil
}

func (s *fakeStore) UpdateDevice(_ context.Context, d kaeruyo.Device, oldARN string) error {
	if s.err != nil {
		return s.err
	}
	delete(s.endpoints, oldARN)
	s.endpoints[d.EndpointARN] = d.ID
	s.devices[d.ID] = d
	return nil
}

func (s *fakeStore) DeleteDevice(_ context.Context, d kaeruyo.Device) error {
	if s.err != nil {
		return s.err
	}
	s.deleted = append(s.deleted, d.ID)
	s.groups[d.GroupID].remove(d.ID)
	delete(s.devices, d.ID)
	return nil
}

func (s *fakeStore) Group(_ context.Context, groupID string) (kaeruyo.Group, error) {
	if s.err != nil {
		return kaeruyo.Group{}, s.err
	}
	g := s.groups[groupID]
	out := kaeruyo.Group{ID: groupID, OwnerID: g.owner}
	for _, id := range g.members {
		out.Members = append(out.Members, s.devices[id])
	}
	return out, nil
}

func (s *fakeStore) CreateInvite(_ context.Context, inv kaeruyo.Invite) error {
	if s.err != nil {
		return s.err
	}
	s.invites[inv.Code] = inv
	return nil
}

func (s *fakeStore) Invite(_ context.Context, code string) (kaeruyo.Invite, error) {
	inv, ok := s.invites[code]
	if s.err != nil {
		return inv, s.err
	}
	if !ok {
		return inv, kaeruyo.ErrNotFound
	}
	return inv, nil
}

func (s *fakeStore) Join(_ context.Context, d kaeruyo.Device, inv kaeruyo.Invite, _ time.Time) error {
	if s.joinErr != nil {
		return s.joinErr
	}
	delete(s.invites, inv.Code)
	s.groups[d.GroupID].remove(d.ID)
	s.groups[inv.GroupID].members = append(s.groups[inv.GroupID].members, d.ID)
	d.GroupID = inv.GroupID
	s.devices[d.ID] = d
	return nil
}

func (s *fakeStore) Leave(_ context.Context, d kaeruyo.Device, newGroupID string) error {
	if s.err != nil {
		return s.err
	}
	s.groups[d.GroupID].remove(d.ID)
	s.groups[newGroupID] = &fakeGroup{owner: d.ID, members: []string{d.ID}}
	d.GroupID = newGroupID
	s.devices[d.ID] = d
	return nil
}

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

type fixture struct {
	svc   *kaeruyo.Service
	store *fakeStore
	push  *fakePusher
	now   time.Time
	ids   int
}

func newFixture() *fixture {
	f := &fixture{store: newFakeStore(), push: &fakePusher{}, now: at0905UTC}
	f.svc = kaeruyo.NewService(kaeruyo.Deps{
		Store: f.store,
		Push:  f.push,
		Now:   func() time.Time { return f.now },
		NewID: f.newID,
		Log:   discard,
	})
	return f
}

// newID 招待コードの形（base32の26文字）を満たす連番を返す
func (f *fixture) newID() string {
	f.ids++
	n := strings.Map(func(r rune) rune { return 'A' + r - '0' }, fmt.Sprint(f.ids))
	return strings.Repeat("Z", 26-len(n)) + n
}

// register 新しい端末を登録し、その認証情報を返す
func (f *fixture) register(t *testing.T, platform, token, name string) kaeruyo.Credentials {
	t.Helper()
	r, err := f.svc.Register(t.Context(), nil, platform, token, name)
	if err != nil {
		t.Fatalf("register %s: %v", name, err)
	}
	return kaeruyo.Credentials{ID: r.DeviceID, Secret: r.Secret}
}

// pair BがAの招待で参加した2人のグループを作る
func (f *fixture) pair(t *testing.T) (a, b kaeruyo.Credentials) {
	t.Helper()
	a = f.register(t, "ios", "aa", "ゆうじ")
	b = f.register(t, "android", "tok-b", "はなこ")
	f.join(t, a, b)
	return a, b
}

// join inviterの招待でjoinerを参加させる
func (f *fixture) join(t *testing.T, inviter, joiner kaeruyo.Credentials) {
	t.Helper()
	inv, err := f.svc.CreateInvite(t.Context(), inviter)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Join(t.Context(), joiner, inv.Code); err != nil {
		t.Fatal(err)
	}
}

func validationMessage(t *testing.T, err error) string {
	t.Helper()
	verr, ok := errors.AsType[*kaeruyo.ValidationError](err)
	if !ok {
		t.Fatalf("want ValidationError, got %v", err)
	}
	return verr.Error()
}

func TestRegisterCreatesDeviceInItsOwnGroupAndStoresOnlySecretHash(t *testing.T) {
	f := newFixture()

	r, err := f.svc.Register(t.Context(), nil, "ios", "0aFF", "ゆうじ")

	if err != nil || r.Secret == "" || r.DeviceID == r.Secret {
		t.Fatalf("got %+v, %v", r, err)
	}
	d := f.store.devices[r.DeviceID]
	want := kaeruyo.Device{ID: r.DeviceID, Platform: kaeruyo.IOS, Name: "ゆうじ", EndpointARN: "arn:ios:0aFF", GroupID: d.GroupID, SecretHash: d.SecretHash}
	if d != want || d.GroupID == "" {
		t.Fatalf("stored %+v", d)
	}
	if d.SecretHash == r.Secret || len(d.SecretHash) != 64 {
		t.Fatalf("secret hash %q", d.SecretHash)
	}
	if g := f.store.groups[d.GroupID]; g.owner != r.DeviceID || !slices.Equal(g.members, []string{r.DeviceID}) {
		t.Fatalf("group %+v", g)
	}
}

func TestRegisterRejectsInvalidInput(t *testing.T) {
	cases := []struct{ platform, token, name, want string }{
		{"windows", "aa", "x", "platform must be ios, ios-production or android"},
		{"ios-production", "zz", "x", "ios token must be hex"},
		{"android", "", "x", "token must be 1-4096 characters"},
		{"android", strings.Repeat("a", 4097), "x", "token must be 1-4096 characters"},
		{"ios", "zz", "x", "ios token must be hex"},
		{"android", "t", "", "name must be 1-20 characters"},
		{"android", "t", strings.Repeat("あ", 21), "name must be 1-20 characters"},
		{"android", "t", "a\nb", "name must not contain control characters"},
		{"android", "t", "\x00", "name must not contain control characters"},
		{"android", "t", "\x7f", "name must not contain control characters"},
		{"android", "t", "\u202eよるか", "name must not contain control characters"},
		{"android", "t", "a\u2066b", "name must not contain control characters"},
		{"android", "t", "a\u2028b", "name must not contain control characters"},
		{"android", "t", "a\u2029b", "name must not contain control characters"},
		{"android", "t", " ", "name must not be blank"},
		{"android", "t", "\u3000 ", "name must not be blank"},
	}
	for _, c := range cases {
		t.Run(c.want, func(t *testing.T) {
			f := newFixture()
			_, err := f.svc.Register(t.Context(), nil, c.platform, c.token, c.name)
			if got := validationMessage(t, err); got != c.want {
				t.Fatalf("got %q", got)
			}
		})
	}
}

func TestRegisterAcceptsJoinersAndVariationSelectors(t *testing.T) {
	f := newFixture()
	// 家族の絵文字はZWJ（U+200D）で、絵文字の表示は異体字セレクタでつなぐので、通さないと名前に使えない
	for _, name := range []string{"👨\u200d👩\u200d👧", "❤\ufe0f", "ゆうじ"} {
		if _, err := f.svc.Register(t.Context(), nil, "android", "t-"+name, name); err != nil {
			t.Fatalf("%q: %v", name, err)
		}
	}
}

func TestRegisterAcceptsIOSProduction(t *testing.T) {
	f := newFixture()
	if _, err := f.svc.Register(t.Context(), nil, "ios-production", "0aff", "とーちゃん"); err != nil {
		t.Fatal(err)
	}
}

func TestRegisterAcceptsBoundaryLengths(t *testing.T) {
	f := newFixture()
	if _, err := f.svc.Register(t.Context(), nil, "android", strings.Repeat("a", 4096), strings.Repeat("あ", 20)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Register(t.Context(), nil, "ios", "A", "x"); err != nil {
		t.Fatal(err)
	}
}

func TestRegisterReplacesOldDeviceThatOwnedTheSameEndpoint(t *testing.T) {
	f := newFixture()
	a, b := f.pair(t)

	again := f.register(t, "android", "tok-b", "はなこ")

	if _, ok := f.store.devices[b.ID]; ok {
		t.Fatal("old device must be deleted")
	}
	if got := f.store.groups[f.store.devices[a.ID].GroupID].members; !slices.Equal(got, []string{a.ID}) {
		t.Fatalf("old group still lists the reinstalled device: %v", got)
	}
	if f.store.endpoints["arn:android:tok-b"] != again.ID {
		t.Fatal("endpoint must point to the new device")
	}
}

func TestRegisterWithCredentialsUpdatesNameAndEndpoint(t *testing.T) {
	f := newFixture()
	a := f.register(t, "ios", "aa", "ゆうじ")

	r, err := f.svc.Register(t.Context(), &a, "ios", "bb", "パパ")

	if err != nil || r.DeviceID != a.ID || r.Secret != "" {
		t.Fatalf("got %+v, %v", r, err)
	}
	d := f.store.devices[a.ID]
	if d.Name != "パパ" || d.EndpointARN != "arn:ios:bb" {
		t.Fatalf("stored %+v", d)
	}
	if _, ok := f.store.endpoints["arn:ios:aa"]; ok {
		t.Fatal("old endpoint index must be removed")
	}
	if len(f.store.deleted) != 0 {
		t.Fatalf("own device must not be deleted: %v", f.store.deleted)
	}
}

func TestRegisterWithCredentialsTakesEndpointFromAnotherDevice(t *testing.T) {
	f := newFixture()
	a := f.register(t, "ios", "aa", "ゆうじ")
	other := f.register(t, "ios", "bb", "よそ")

	if _, err := f.svc.Register(t.Context(), &a, "ios", "bb", "ゆうじ"); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(f.store.deleted, []string{other.ID}) {
		t.Fatalf("deleted %v", f.store.deleted)
	}
}

func TestRegisterWithWrongSecretIsUnauthorized(t *testing.T) {
	f := newFixture()
	a := f.register(t, "ios", "aa", "ゆうじ")
	for _, c := range []kaeruyo.Credentials{{ID: a.ID, Secret: "wrong"}, {ID: "nobody", Secret: a.Secret}, {ID: a.ID}, {Secret: a.Secret}} {
		if _, err := f.svc.Register(t.Context(), &c, "ios", "aa", "x"); !errors.Is(err, kaeruyo.ErrUnauthorized) {
			t.Fatalf("%+v: got %v", c, err)
		}
	}
}

func TestRegisterPropagatesUpstreamErrors(t *testing.T) {
	f := newFixture()
	f.push.createErr = errors.New("sns down")
	if _, err := f.svc.Register(t.Context(), nil, "ios", "aa", "x"); err == nil || err.Error() != "sns down" {
		t.Fatalf("got %v", err)
	}

	f = newFixture()
	a := f.register(t, "ios", "aa", "x")
	f.push.createErr = errors.New("sns down")
	if _, err := f.svc.Register(t.Context(), &a, "ios", "aa", "x"); err == nil {
		t.Fatal("want error")
	}

	f = newFixture()
	f.store.err = errors.New("ddb down")
	if _, err := f.svc.Register(t.Context(), nil, "ios", "aa", "x"); !errors.Is(err, f.store.err) {
		t.Fatalf("got %v", err)
	}
}

// failOn 指定した操作だけを失敗させるストア。途中の段階の誤りを確かめるため
type failOn struct {
	*fakeStore
	op    string
	after int // op の呼び出しのうち、成功させる回数
	seen  int
}

var errLate = errors.New("late failure")

func (s *failOn) fail(op string) error {
	if s.op != op {
		return nil
	}
	s.seen++
	if s.seen > s.after {
		return errLate
	}
	return nil
}

func (s *failOn) CreateInvite(ctx context.Context, inv kaeruyo.Invite) error {
	if err := s.fail("createInvite"); err != nil {
		return err
	}
	return s.fakeStore.CreateInvite(ctx, inv)
}

func (s *failOn) Invite(ctx context.Context, code string) (kaeruyo.Invite, error) {
	if err := s.fail("invite"); err != nil {
		return kaeruyo.Invite{}, err
	}
	return s.fakeStore.Invite(ctx, code)
}

func (s *failOn) DeleteDevice(ctx context.Context, d kaeruyo.Device) error {
	if err := s.fail("delete"); err != nil {
		return err
	}
	return s.fakeStore.DeleteDevice(ctx, d)
}

func (s *failOn) CreateDevice(ctx context.Context, d kaeruyo.Device) error {
	if err := s.fail("create"); err != nil {
		return err
	}
	return s.fakeStore.CreateDevice(ctx, d)
}

func (s *failOn) UpdateDevice(ctx context.Context, d kaeruyo.Device, old string) error {
	if err := s.fail("update"); err != nil {
		return err
	}
	return s.fakeStore.UpdateDevice(ctx, d, old)
}

func (s *failOn) DeviceByEndpoint(ctx context.Context, arn string) (kaeruyo.Device, error) {
	if err := s.fail("byEndpoint"); err != nil {
		return kaeruyo.Device{}, err
	}
	return s.fakeStore.DeviceByEndpoint(ctx, arn)
}

func (s *failOn) Group(ctx context.Context, g string) (kaeruyo.Group, error) {
	if err := s.fail("group"); err != nil {
		return kaeruyo.Group{}, err
	}
	return s.fakeStore.Group(ctx, g)
}

func (s *failOn) Leave(ctx context.Context, d kaeruyo.Device, g string) error {
	if err := s.fail("leave"); err != nil {
		return err
	}
	return s.fakeStore.Leave(ctx, d, g)
}

func (s *failOn) Join(ctx context.Context, d kaeruyo.Device, inv kaeruyo.Invite, now time.Time) error {
	if err := s.fail("join"); err != nil {
		return err
	}
	return s.fakeStore.Join(ctx, d, inv, now)
}

func (f *fixture) failing(op string) *kaeruyo.Service { return f.failingAfter(op, 0) }

func (f *fixture) failingAfter(op string, after int) *kaeruyo.Service {
	return kaeruyo.NewService(kaeruyo.Deps{
		Store: &failOn{fakeStore: f.store, op: op, after: after},
		Push:  f.push,
		Now:   func() time.Time { return f.now },
		NewID: f.newID,
		Log:   discard,
	})
}

func TestRegisterReportsEachStoreStepFailure(t *testing.T) {
	for _, op := range []string{"byEndpoint", "delete", "create"} {
		t.Run(op, func(t *testing.T) {
			f := newFixture()
			f.register(t, "ios", "aa", "x")
			if _, err := f.failing(op).Register(t.Context(), nil, "ios", "aa", "x"); !errors.Is(err, errLate) {
				t.Fatalf("got %v", err)
			}
		})
	}
	for _, op := range []string{"byEndpoint", "update"} {
		t.Run("auth-"+op, func(t *testing.T) {
			f := newFixture()
			a := f.register(t, "ios", "aa", "x")
			if _, err := f.failing(op).Register(t.Context(), &a, "ios", "aa", "x"); !errors.Is(err, errLate) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestCreateInviteExpiresInFiveMinutes(t *testing.T) {
	f := newFixture()
	a := f.register(t, "ios", "aa", "ゆうじ")

	inv, err := f.svc.CreateInvite(t.Context(), a)

	if err != nil || !inv.ExpiresAt.Equal(at0905UTC.Add(5*time.Minute)) {
		t.Fatalf("got %+v, %v", inv, err)
	}
	stored := f.store.invites[inv.Code]
	if stored.GroupID != f.store.devices[a.ID].GroupID || stored.InviterName != "ゆうじ" || stored.InviterID != a.ID {
		t.Fatalf("stored %+v", stored)
	}
}

func TestPreviewInviteShowsInviterAndMembers(t *testing.T) {
	f := newFixture()
	a := f.register(t, "ios", "aa", "ゆうじ")
	b := f.register(t, "android", "bb", "はなこ")
	inv, _ := f.svc.CreateInvite(t.Context(), a)

	p, err := f.svc.PreviewInvite(t.Context(), b, inv.Code)

	if err != nil || p.InviterName != "ゆうじ" || !slices.Equal(p.Members, []string{"ゆうじ"}) {
		t.Fatalf("got %+v, %v", p, err)
	}
}

func TestInviteCodeMustBeWellFormed(t *testing.T) {
	f := newFixture()
	a := f.register(t, "ios", "aa", "x")
	for _, code := range []string{"", "ABC", validCode + "A", strings.ToLower(validCode), "ABCDEFGHIJKLMNOPQRSTUVWXY1", "ABCDEFGHIJKLMNOPQRSTUVWXY8"} {
		if _, err := f.svc.PreviewInvite(t.Context(), a, code); validationMessage(t, err) != "invalid invite code" {
			t.Fatalf("%q accepted", code)
		}
		if _, err := f.svc.Join(t.Context(), a, code); validationMessage(t, err) != "invalid invite code" {
			t.Fatalf("%q accepted", code)
		}
	}
	if _, err := f.svc.PreviewInvite(t.Context(), a, "ABCDEFGHIJKLMNOPQRSTUVW234"); !errors.Is(err, kaeruyo.ErrInviteGone) {
		t.Fatalf("digits 2-7 are base32: %v", err)
	}
}

func TestUnknownOrExpiredInviteIsGone(t *testing.T) {
	f := newFixture()
	a := f.register(t, "ios", "aa", "ゆうじ")
	b := f.register(t, "android", "bb", "はなこ")
	_, errU := f.svc.PreviewInvite(t.Context(), b, validCode)
	_, errUJ := f.svc.Join(t.Context(), b, validCode)
	if !errors.Is(errU, kaeruyo.ErrInviteGone) || !errors.Is(errUJ, kaeruyo.ErrInviteGone) {
		t.Fatalf("unknown: got %v, %v", errU, errUJ)
	}
	inv, _ := f.svc.CreateInvite(t.Context(), a)

	f.now = inv.ExpiresAt
	_, errP := f.svc.PreviewInvite(t.Context(), b, inv.Code)
	_, errJ := f.svc.Join(t.Context(), b, inv.Code)

	if !errors.Is(errP, kaeruyo.ErrInviteGone) || !errors.Is(errJ, kaeruyo.ErrInviteGone) {
		t.Fatalf("expired: got %v, %v", errP, errJ)
	}
}

func TestInviteStillValidOneSecondBeforeExpiry(t *testing.T) {
	f := newFixture()
	a := f.register(t, "ios", "aa", "ゆうじ")
	b := f.register(t, "android", "bb", "はなこ")
	inv, _ := f.svc.CreateInvite(t.Context(), a)

	f.now = inv.ExpiresAt.Add(-time.Second)

	if _, err := f.svc.PreviewInvite(t.Context(), b, inv.Code); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Join(t.Context(), b, inv.Code); err != nil {
		t.Fatal(err)
	}
}

func TestJoinMovesDeviceIntoInvitersGroup(t *testing.T) {
	f := newFixture()
	a, b := f.pair(t)

	g, err := f.svc.Group(t.Context(), b)

	want := []kaeruyo.Member{{ID: a.ID, Name: "ゆうじ", Platform: kaeruyo.IOS, Owner: true}, {ID: b.ID, Name: "はなこ", Platform: kaeruyo.Android, Self: true}}
	if err != nil || !slices.Equal(g, want) {
		t.Fatalf("got %+v, %v", g, err)
	}
	if f.store.devices[a.ID].GroupID != f.store.devices[b.ID].GroupID {
		t.Fatal("not in the same group")
	}
}

func TestJoinReturnsMemberNames(t *testing.T) {
	f := newFixture()
	a := f.register(t, "ios", "aa", "ゆうじ")
	b := f.register(t, "android", "bb", "はなこ")
	inv, _ := f.svc.CreateInvite(t.Context(), a)

	names, err := f.svc.Join(t.Context(), b, inv.Code)

	if err != nil || !slices.Equal(names, []string{"ゆうじ", "はなこ"}) {
		t.Fatalf("got %v, %v", names, err)
	}
}

func TestJoinOwnGroupIsRejected(t *testing.T) {
	f := newFixture()
	a := f.register(t, "ios", "aa", "ゆうじ")
	inv, _ := f.svc.CreateInvite(t.Context(), a)

	_, err := f.svc.Join(t.Context(), a, inv.Code)

	if validationMessage(t, err) != "already a member" {
		t.Fatalf("got %v", err)
	}
}

func TestJoinPassesStoreConflicts(t *testing.T) {
	for _, want := range []error{kaeruyo.ErrGroupFull, kaeruyo.ErrInviteGone, kaeruyo.ErrConflict} {
		f := newFixture()
		a := f.register(t, "ios", "aa", "ゆうじ")
		b := f.register(t, "android", "bb", "はなこ")
		inv, _ := f.svc.CreateInvite(t.Context(), a)
		f.store.joinErr = want

		if _, err := f.svc.Join(t.Context(), b, inv.Code); !errors.Is(err, want) {
			t.Fatalf("got %v, want %v", err, want)
		}
	}
}

func TestPreviewAndJoinReportMemberListFailure(t *testing.T) {
	f := newFixture()
	a := f.register(t, "ios", "aa", "ゆうじ")
	b := f.register(t, "android", "bb", "はなこ")
	inv, _ := f.svc.CreateInvite(t.Context(), a)
	svc := f.failing("group")

	_, errP := svc.PreviewInvite(t.Context(), b, inv.Code)
	_, errJ := svc.Join(t.Context(), b, inv.Code)

	if !errors.Is(errP, errLate) || !errors.Is(errJ, errLate) {
		t.Fatalf("got %v, %v", errP, errJ)
	}
	if _, err := f.failing("join").Join(t.Context(), b, validCode); !errors.Is(err, kaeruyo.ErrInviteGone) {
		t.Fatalf("got %v", err)
	}
}

func TestSendPushesToEveryMemberExceptSender(t *testing.T) {
	f := newFixture()
	a, _ := f.pair(t)
	f.join(t, a, f.register(t, "android", "tok-c", "けんた"))
	f.register(t, "android", "outsider", "よそ")
	f.push.pushed = nil

	r, err := f.svc.Send(t.Context(), a)

	if err != nil || r != (kaeruyo.SendResult{Sent: 2}) {
		t.Fatalf("got %+v, %v", r, err)
	}
	if !slices.Equal(f.push.pushed, []string{"arn:android:tok-b", "arn:android:tok-c"}) {
		t.Fatalf("pushed %v", f.push.pushed)
	}
	if f.push.body != "ゆうじが今から帰ります（18:05）" {
		t.Fatalf("body %q", f.push.body)
	}
}

func TestSendAloneSendsNothing(t *testing.T) {
	f := newFixture()
	a := f.register(t, "ios", "aa", "ゆうじ")

	r, err := f.svc.Send(t.Context(), a)

	if err != nil || r != (kaeruyo.SendResult{}) || len(f.push.pushed) != 0 {
		t.Fatalf("got %+v, %v, %v", r, err, f.push.pushed)
	}
}

func TestSendSkipsDisabledAndFailingEndpoints(t *testing.T) {
	f := newFixture()
	a, _ := f.pair(t)
	f.join(t, a, f.register(t, "android", "tok-c", "けんた"))
	f.push.pushErr = map[string]error{"arn:android:tok-b": fmt.Errorf("publish: %w", kaeruyo.ErrEndpointDisabled)}

	r, err := f.svc.Send(t.Context(), a)

	if err != nil || r != (kaeruyo.SendResult{Sent: 1, Skipped: 1}) {
		t.Fatalf("got %+v, %v", r, err)
	}

	f.push.pushErr["arn:android:tok-c"] = errors.New("throttled")
	r, err = f.svc.Send(t.Context(), a)
	if err != nil || r != (kaeruyo.SendResult{Skipped: 2}) {
		t.Fatalf("one disabled and one failing must not be an upstream error: %+v, %v", r, err)
	}
}

func TestSendFailsWhenEveryPushFails(t *testing.T) {
	f := newFixture()
	a, _ := f.pair(t)
	boom := errors.New("throttled")
	f.push.pushErr = map[string]error{"arn:android:tok-b": boom}

	if _, err := f.svc.Send(t.Context(), a); !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
}

func TestSendToOnlyDisabledEndpointsIsNotAnError(t *testing.T) {
	f := newFixture()
	a, _ := f.pair(t)
	f.push.pushErr = map[string]error{"arn:android:tok-b": kaeruyo.ErrEndpointDisabled}

	if r, err := f.svc.Send(t.Context(), a); err != nil || r != (kaeruyo.SendResult{Skipped: 1}) {
		t.Fatalf("got %+v, %v", r, err)
	}
}

func TestLeaveMovesDeviceIntoANewGroupAlone(t *testing.T) {
	f := newFixture()
	a, b := f.pair(t)

	names, err := f.svc.Leave(t.Context(), b)

	if err != nil || !slices.Equal(names, []string{"はなこ"}) {
		t.Fatalf("got %v, %v", names, err)
	}
	if r, _ := f.svc.Send(t.Context(), a); r != (kaeruyo.SendResult{}) {
		t.Fatalf("left member still receives: %+v", r)
	}
}

func TestAuthenticatedCallsRejectBadCredentials(t *testing.T) {
	f := newFixture()
	a := f.register(t, "ios", "aa", "ゆうじ")
	bad := kaeruyo.Credentials{ID: a.ID, Secret: "nope"}
	ctx := t.Context()
	calls := map[string]func() error{
		"invite":  func() error { _, err := f.svc.CreateInvite(ctx, bad); return err },
		"preview": func() error { _, err := f.svc.PreviewInvite(ctx, bad, validCode); return err },
		"join":    func() error { _, err := f.svc.Join(ctx, bad, validCode); return err },
		"group":   func() error { _, err := f.svc.Group(ctx, bad); return err },
		"leave":   func() error { _, err := f.svc.Leave(ctx, bad); return err },
		"send":    func() error { _, err := f.svc.Send(ctx, bad); return err },
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, kaeruyo.ErrUnauthorized) {
			t.Fatalf("%s: got %v", name, err)
		}
	}
}

func TestAuthenticatedCallsPropagateStoreErrors(t *testing.T) {
	f := newFixture()
	a, _ := f.pair(t)
	inv, _ := f.svc.CreateInvite(t.Context(), a)
	boom := errors.New("ddb down")
	f.store.err = boom
	ctx := t.Context()
	calls := map[string]func() error{
		"invite":  func() error { _, err := f.svc.CreateInvite(ctx, a); return err },
		"preview": func() error { _, err := f.svc.PreviewInvite(ctx, a, inv.Code); return err },
		"join":    func() error { _, err := f.svc.Join(ctx, a, inv.Code); return err },
		"group":   func() error { _, err := f.svc.Group(ctx, a); return err },
		"leave":   func() error { _, err := f.svc.Leave(ctx, a); return err },
		"send":    func() error { _, err := f.svc.Send(ctx, a); return err },
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, boom) {
			t.Fatalf("%s: got %v", name, err)
		}
	}
}

func TestStepFailuresAfterAuthenticationAreReported(t *testing.T) {
	f := newFixture()
	a, _ := f.pair(t)
	inv, _ := f.svc.CreateInvite(t.Context(), a)
	f.store.invites[inv.Code] = inv
	ctx := t.Context()
	for op, call := range map[string]func(*kaeruyo.Service) error{
		"group": func(s *kaeruyo.Service) error { _, err := s.Group(ctx, a); return err },
		"group-send": func(s *kaeruyo.Service) error {
			_, err := s.Send(ctx, a)
			return err
		},
	} {
		svc := f.failing(strings.TrimSuffix(op, "-send"))
		if err := call(svc); !errors.Is(err, errLate) {
			t.Fatalf("%s: got %v", op, err)
		}
	}
	f.store.err = errors.New("invite write failed")
	if _, err := f.svc.CreateInvite(ctx, a); err == nil {
		t.Fatal("want error")
	}
}

func TestJoinNotifiesExistingMembersButNotTheJoiner(t *testing.T) {
	f := newFixture()
	f.pair(t)

	if !slices.Equal(f.push.pushed, []string{"arn:ios:aa"}) {
		t.Fatalf("pushed %v", f.push.pushed)
	}
	if f.push.body != "はなこさんがグループに参加しました" {
		t.Fatalf("body %q", f.push.body)
	}
}

func TestJoinSucceedsWhenTheJoinNotificationFails(t *testing.T) {
	f := newFixture()
	f.push.pushErr = map[string]error{"arn:ios:aa": errors.New("throttled")}
	a, b := f.pair(t)

	if f.store.devices[a.ID].GroupID != f.store.devices[b.ID].GroupID {
		t.Fatal("join must not depend on the notification")
	}
}

func TestOwnerRemovesMemberIntoTheirOwnGroup(t *testing.T) {
	f := newFixture()
	a, b := f.pair(t)

	names, err := f.svc.Remove(t.Context(), a, b.ID)

	if err != nil || !slices.Equal(names, []string{"ゆうじ"}) {
		t.Fatalf("got %v, %v", names, err)
	}
	g := f.store.groups[f.store.devices[b.ID].GroupID]
	if g.owner != b.ID || !slices.Equal(g.members, []string{b.ID}) {
		t.Fatalf("removed member's group %+v", g)
	}
}

func TestRemoveRules(t *testing.T) {
	f := newFixture()
	a, b := f.pair(t)

	if _, err := f.svc.Remove(t.Context(), b, a.ID); !errors.Is(err, kaeruyo.ErrNotOwner) {
		t.Fatalf("member removing owner: %v", err)
	}
	if _, err := f.svc.Remove(t.Context(), a, a.ID); validationMessage(t, err) != "owner cannot be removed" {
		t.Fatalf("owner removing self: %v", err)
	}
	if _, err := f.svc.Remove(t.Context(), a, "stranger"); !errors.Is(err, kaeruyo.ErrNotFound) {
		t.Fatalf("unknown member: %v", err)
	}
	if _, err := f.svc.Remove(t.Context(), kaeruyo.Credentials{ID: a.ID, Secret: "x"}, b.ID); !errors.Is(err, kaeruyo.ErrUnauthorized) {
		t.Fatalf("bad credentials: %v", err)
	}
}

func TestRemoveReportsStoreFailures(t *testing.T) {
	for _, op := range []string{"group", "leave"} {
		f := newFixture()
		a, b := f.pair(t)
		if _, err := f.failing(op).Remove(t.Context(), a, b.ID); !errors.Is(err, errLate) {
			t.Fatalf("%s: got %v", op, err)
		}
	}
}

// trio AがBとCを招待した3人のグループを作る
func (f *fixture) trio(t *testing.T) (a, b, c kaeruyo.Credentials) {
	t.Helper()
	a, b = f.pair(t)
	c = f.register(t, "android", "tok-c", "けんた")
	f.join(t, a, c)
	return a, b, c
}

func (f *fixture) aloneAsOwner(t *testing.T, c kaeruyo.Credentials) {
	t.Helper()
	g := f.store.groups[f.store.devices[c.ID].GroupID]
	if g.owner != c.ID || !slices.Equal(g.members, []string{c.ID}) {
		t.Fatalf("%s is not alone as owner: %+v", c.ID, g)
	}
}

func TestOwnerLeavingClosesTheGroup(t *testing.T) {
	f := newFixture()
	a, b, c := f.trio(t)

	names, err := f.svc.Leave(t.Context(), a)

	if err != nil || !slices.Equal(names, []string{"ゆうじ"}) {
		t.Fatalf("got %v, %v", names, err)
	}
	f.aloneAsOwner(t, a)
	f.aloneAsOwner(t, b)
	f.aloneAsOwner(t, c)
}

func TestMemberLeavingKeepsTheOwnersGroup(t *testing.T) {
	f := newFixture()
	a, b, c := f.trio(t)

	if _, err := f.svc.Leave(t.Context(), b); err != nil {
		t.Fatal(err)
	}

	g := f.store.groups[f.store.devices[a.ID].GroupID]
	if g.owner != a.ID || !slices.Equal(g.members, []string{a.ID, c.ID}) {
		t.Fatalf("group %+v", g)
	}
	f.aloneAsOwner(t, b)
}

func TestOwnerJoiningAnotherGroupClosesTheirGroupFirst(t *testing.T) {
	f := newFixture()
	a, b := f.pair(t)
	d := f.register(t, "ios", "dd", "じろう")
	inv, _ := f.svc.CreateInvite(t.Context(), d)

	p, err := f.svc.PreviewInvite(t.Context(), a, inv.Code)
	if err != nil || !p.ClosesGroup {
		t.Fatalf("preview must warn the owner: %+v, %v", p, err)
	}
	if _, err := f.svc.Join(t.Context(), a, inv.Code); err != nil {
		t.Fatal(err)
	}

	f.aloneAsOwner(t, b)
	if f.store.devices[a.ID].GroupID != f.store.devices[d.ID].GroupID {
		t.Fatal("owner did not move")
	}
}

func TestPreviewDoesNotWarnWhenNothingCloses(t *testing.T) {
	f := newFixture()
	a, b := f.pair(t)
	e := f.register(t, "ios", "ee", "さぶろう")
	inv, _ := f.svc.CreateInvite(t.Context(), e)

	for _, who := range []kaeruyo.Credentials{b, f.register(t, "ios", "ff", "しろう")} {
		if p, err := f.svc.PreviewInvite(t.Context(), who, inv.Code); err != nil || p.ClosesGroup {
			t.Fatalf("got %+v, %v", p, err)
		}
	}
	_ = a
}

func TestOwnerJoinStopsWhenClosingFails(t *testing.T) {
	f := newFixture()
	a, _ := f.pair(t)
	d := f.register(t, "ios", "dd", "じろう")
	inv, _ := f.svc.CreateInvite(t.Context(), d)

	if _, err := f.failing("leave").Join(t.Context(), a, inv.Code); !errors.Is(err, errLate) {
		t.Fatalf("got %v", err)
	}
	if _, err := f.failing("leave").Leave(t.Context(), a); !errors.Is(err, errLate) {
		t.Fatalf("owner leave: got %v", err)
	}
}

func TestReinstalledOwnerClosesTheOldGroup(t *testing.T) {
	f := newFixture()
	_, b := f.pair(t)

	f.register(t, "ios", "aa", "ゆうじ")

	f.aloneAsOwner(t, b)
}

func TestReinstallStopsWhenClosingTheOldGroupFails(t *testing.T) {
	f := newFixture()
	f.pair(t)

	for _, op := range []string{"group", "leave"} {
		if _, err := f.failing(op).Register(t.Context(), nil, "ios", "aa", "ゆうじ"); !errors.Is(err, errLate) {
			t.Fatalf("%s: got %v", op, err)
		}
	}
}

func TestLaterStepFailuresAreReported(t *testing.T) {
	f := newFixture()
	a, b := f.pair(t)
	d := f.register(t, "ios", "dd", "じろう")
	inv, _ := f.svc.CreateInvite(t.Context(), d)
	ctx := t.Context()
	cases := []struct {
		name string
		call func() error
	}{
		{"createInvite", func() error { _, err := f.failing("createInvite").CreateInvite(ctx, a); return err }},
		{"invite", func() error { _, err := f.failing("invite").PreviewInvite(ctx, a, inv.Code); return err }},
		{"second group in preview", func() error {
			_, err := f.failingAfter("group", 1).PreviewInvite(ctx, a, inv.Code)
			return err
		}},
		{"group after join", func() error {
			_, err := f.failingAfter("group", 2).Join(ctx, b, inv.Code)
			return err
		}},
		{"member leave", func() error { _, err := f.failing("leave").Leave(ctx, b); return err }},
	}
	for _, c := range cases {
		if err := c.call(); !errors.Is(err, errLate) {
			t.Fatalf("%s: got %v", c.name, err)
		}
	}
}

func TestSendSucceedsWhenSomeRecipientsFail(t *testing.T) {
	f := newFixture()
	a, _, _ := f.trio(t)
	f.push.pushErr = map[string]error{"arn:android:tok-c": errors.New("throttled")}

	r, err := f.svc.Send(t.Context(), a)

	if err != nil || r != (kaeruyo.SendResult{Sent: 1, Skipped: 1}) {
		t.Fatalf("got %+v, %v", r, err)
	}
}

func TestInviteFromSomeoneWhoLeftTheGroupIsGone(t *testing.T) {
	f := newFixture()
	a := f.register(t, "ios", "aa", "ゆうじ")
	stale, _ := f.svc.CreateInvite(t.Context(), a)
	d := f.register(t, "ios", "dd", "じろう")
	f.join(t, d, a)
	c := f.register(t, "android", "cc", "けんた")

	_, errP := f.svc.PreviewInvite(t.Context(), c, stale.Code)
	_, errJ := f.svc.Join(t.Context(), c, stale.Code)

	if !errors.Is(errP, kaeruyo.ErrInviteGone) || !errors.Is(errJ, kaeruyo.ErrInviteGone) {
		t.Fatalf("got %v, %v", errP, errJ)
	}
}

func TestOwnerJoiningFullGroupKeepsOwnGroup(t *testing.T) {
	f := newFixture()
	a, b := f.pair(t)
	x := f.register(t, "android", "tok-x", "満員")
	for i := range kaeruyo.MaxMembers - 1 {
		f.join(t, x, f.register(t, "android", fmt.Sprintf("tok-%d", i), fmt.Sprintf("m%d", i)))
	}
	inv, err := f.svc.CreateInvite(t.Context(), x)
	if err != nil {
		t.Fatal(err)
	}

	_, previewErr := f.svc.PreviewInvite(t.Context(), a, inv.Code)
	_, joinErr := f.svc.Join(t.Context(), a, inv.Code)

	if !errors.Is(previewErr, kaeruyo.ErrGroupFull) || !errors.Is(joinErr, kaeruyo.ErrGroupFull) {
		t.Fatalf("preview %v, join %v", previewErr, joinErr)
	}
	if f.store.devices[a.ID].GroupID != f.store.devices[b.ID].GroupID {
		t.Fatal("a failed join must not dissolve the owner's group")
	}
}

func TestJoinAcceptsGroupWithOneSeatLeft(t *testing.T) {
	f := newFixture()
	x := f.register(t, "android", "tok-x", "残り1")
	for i := range kaeruyo.MaxMembers - 2 {
		f.join(t, x, f.register(t, "android", fmt.Sprintf("tok-%d", i), fmt.Sprintf("m%d", i)))
	}
	last := f.register(t, "android", "tok-last", "最後")

	f.join(t, x, last)

	if got := len(f.store.groups[f.store.devices[x.ID].GroupID].members); got != kaeruyo.MaxMembers {
		t.Fatalf("members %d", got)
	}
}
