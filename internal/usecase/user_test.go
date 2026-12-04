package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

type fakeUsers struct {
	byUID map[string]domain.User
	// もらった評価（公開されたもの）
	ratingAvg   float64
	ratingCount int
	received    []domain.ReceivedRating
}

func newFakeUsers() *fakeUsers { return &fakeUsers{byUID: map[string]domain.User{}} }

func (f *fakeUsers) FindByFirebaseUID(_ context.Context, uid string) (domain.User, error) {
	u, ok := f.byUID[uid]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (f *fakeUsers) Create(_ context.Context, u domain.User) (domain.User, error) {
	if _, ok := f.byUID[u.FirebaseUID]; ok {
		return domain.User{}, domain.ErrDuplicate
	}
	u.ID = uint64(len(f.byUID) + 1)
	u.EmailNotify = true // DB の既定値と同じ
	f.byUID[u.FirebaseUID] = u
	return u, nil
}

func (f *fakeUsers) SetNotifyLang(_ context.Context, id uint64, lang domain.Lang) error {
	for k, u := range f.byUID {
		if u.ID == id {
			u.NotifyLang = lang
			f.byUID[k] = u
		}
	}
	return nil
}

func (f *fakeUsers) SetEmailNotify(_ context.Context, id uint64, on bool) error {
	for k, u := range f.byUID {
		if u.ID == id {
			u.EmailNotify = on
			f.byUID[k] = u
		}
	}
	return nil
}

func (f *fakeUsers) SetDemo(_ context.Context, id uint64, demo bool) error {
	for k, u := range f.byUID {
		if u.ID == id {
			u.IsDemo = demo
			f.byUID[k] = u
		}
	}
	return nil
}

func TestMe_MarksDemoAddedLater(t *testing.T) {
	repo := newFakeUsers()
	id := domain.AuthIdentity{FirebaseUID: "u1", Email: "demo@example.com"}
	if _, err := NewUserUsecase(repo, nil).Register(context.Background(), id, regInput("デモ")); err != nil {
		t.Fatal(err)
	}
	// メールアドレスの確認が済んでいない間は、あとから一覧に加えても印を付けない
	uc := NewUserUsecase(repo, []string{"demo@example.com"})
	if me, err := uc.Me(context.Background(), id); err != nil || me.IsDemo || repo.byUID["u1"].IsDemo {
		t.Errorf("unverified me = %+v, %v", me, err)
	}
	id.EmailVerified = true
	me, err := uc.Me(context.Background(), id)
	if err != nil || !me.IsDemo || !repo.byUID["u1"].IsDemo {
		t.Errorf("me = %+v, %v", me, err)
	}
}

// テスト用アカウントのアドレス（DEMO_EMAILS）は、メールアドレスの確認が済むまで登録できない
// （テスト用アカウントは自動で購入し、住所・支払い方法も求められないので、確認していないアドレスで名乗らせない）。
func TestRegister_DemoEmailNeedsVerification(t *testing.T) {
	repo := newFakeUsers()
	uc := NewUserUsecase(repo, []string{"demo-buyer@example.com"})
	id := domain.AuthIdentity{FirebaseUID: "u1", Email: "Demo-Buyer@example.com"}
	if _, err := uc.Register(context.Background(), id, regInput("なりすまし")); codeOf(err) != "email_not_verified" || kindOf(err) != domain.KindForbidden {
		t.Fatalf("unverified demo email: %v", err)
	}
	if len(repo.byUID) != 0 {
		t.Fatal("no user should be created")
	}
	// ふつうのアドレスは、確認の前でも登録できる（いままでどおり）
	if _, err := uc.Register(context.Background(), domain.AuthIdentity{FirebaseUID: "u2", Email: "someone@example.com"}, regInput("ふつう")); err != nil {
		t.Errorf("normal email: %v", err)
	}
	id.EmailVerified = true
	if u, err := uc.Register(context.Background(), id, regInput("デモ")); err != nil || !u.IsDemo {
		t.Errorf("verified demo email = %+v, %v", u, err)
	}
}

func (f *fakeUsers) FindByID(_ context.Context, id uint64) (domain.User, error) {
	for _, u := range f.byUID {
		if u.ID == id {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}
func (f *fakeUsers) UpdateProfile(_ context.Context, id uint64, name, bio, avatar *string) error {
	for k, u := range f.byUID {
		if u.ID == id {
			if name != nil {
				u.DisplayName = *name
			}
			if bio != nil {
				u.Bio = *bio
			}
			if avatar != nil {
				u.AvatarName = *avatar
			}
			f.byUID[k] = u
		}
	}
	return nil
}
func (f *fakeUsers) CompletedTrades(context.Context, uint64) (int, error) { return 0, nil }
func (f *fakeUsers) RatingSummary(context.Context, uint64, time.Time) (float64, int, error) {
	return f.ratingAvg, f.ratingCount, nil
}
func (f *fakeUsers) ReceivedRatings(_ context.Context, _ uint64, _ time.Time, limit int) ([]domain.ReceivedRating, error) {
	if len(f.received) > limit {
		return f.received[:limit], nil
	}
	return f.received, nil
}

func codeOf(err error) string {
	var de *domain.Error
	if errors.As(err, &de) {
		return de.Code
	}
	return ""
}

func kindOf(err error) domain.ErrorKind {
	var de *domain.Error
	if errors.As(err, &de) {
		return de.Kind
	}
	return 0
}

func TestMe_NotRegistered(t *testing.T) {
	uc := NewUserUsecase(newFakeUsers(), nil)
	_, err := uc.Me(context.Background(), domain.AuthIdentity{FirebaseUID: "u1"})
	if kindOf(err) != domain.KindNotFound {
		t.Fatalf("err = %v, want not found", err)
	}
}

func TestRegister_CreatesOnceAndMarksDemo(t *testing.T) {
	repo := newFakeUsers()
	uc := NewUserUsecase(repo, []string{"Demo-Buyer@example.com"})
	id := domain.AuthIdentity{FirebaseUID: "u1", Email: "demo-buyer@example.com", EmailVerified: true}

	u, err := uc.Register(context.Background(), id, regInput("  たろう  "))
	if err != nil {
		t.Fatal(err)
	}
	if u.DisplayName != "たろう" || u.Role != domain.RoleUser || !u.IsDemo {
		t.Errorf("got %+v", u)
	}
	again, err := uc.Register(context.Background(), id, regInput("別の名前"))
	if err != nil || again.ID != u.ID || again.DisplayName != "たろう" {
		t.Errorf("second register = %+v, %v", again, err)
	}
	if me, err := uc.Me(context.Background(), id); err != nil || me.ID != u.ID {
		t.Errorf("Me = %+v, %v", me, err)
	}
}

func TestRegister_InvalidName(t *testing.T) {
	uc := NewUserUsecase(newFakeUsers(), nil)
	for _, name := range []string{"", "   ", strings.Repeat("あ", 51)} {
		_, err := uc.Register(context.Background(), domain.AuthIdentity{FirebaseUID: "u1"}, regInput(name))
		if kindOf(err) != domain.KindBadRequest {
			t.Errorf("name %q: err = %v", name, err)
		}
	}
	if _, err := uc.Register(context.Background(), domain.AuthIdentity{FirebaseUID: "u1"}, regInput(strings.Repeat("あ", 50))); err != nil {
		t.Errorf("50 chars should be ok: %v", err)
	}
}

func TestUpdateProfile(t *testing.T) {
	repo := newFakeUsers()
	uc := NewUserUsecase(repo, nil)
	u, _ := uc.Register(context.Background(), domain.AuthIdentity{FirebaseUID: "u1"}, regInput("たろう"))
	bio := "  ガジェットが好きです  "
	got, err := uc.UpdateProfile(context.Background(), u, nil, &bio)
	if err != nil || got.Bio != "ガジェットが好きです" || got.DisplayName != "たろう" {
		t.Fatalf("update = %+v, %v", got, err)
	}
	long := strings.Repeat("あ", 161)
	if _, err := uc.UpdateProfile(context.Background(), u, nil, &long); kindOf(err) != domain.KindBadRequest {
		t.Errorf("long bio: %v", err)
	}
	empty := " "
	if _, err := uc.UpdateProfile(context.Background(), u, &empty, nil); kindOf(err) != domain.KindBadRequest {
		t.Errorf("empty name: %v", err)
	}
}

func (f *fakeUsers) SetPersonal(_ context.Context, id uint64, p domain.Personal) error {
	for k, u := range f.byUID {
		if u.ID == id {
			u.Personal = p
			f.byUID[k] = u
		}
	}
	return nil
}

// regInput は、会員登録の入力（本人の情報と同意がそろったもの）。
func regInput(name string) RegisterInput {
	return RegisterInput{DisplayName: name, FamilyName: "山田", GivenName: "太郎", FamilyKana: "ヤマダ", GivenKana: "タロウ",
		BirthDate: "2004-04-01", AgreeTerms: true, EmailNotify: true}
}
