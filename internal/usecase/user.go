package usecase

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// UserUsecase は、ログインした人の情報を扱う。
type UserUsecase struct {
	users     domain.UserRepository
	demoEmail map[string]bool
	now       func() time.Time
}

// NewUserUsecase を作る。demoEmails のメールアドレスで登録した人はテスト用アカウントにする。
func NewUserUsecase(users domain.UserRepository, demoEmails []string) *UserUsecase {
	m := make(map[string]bool, len(demoEmails))
	for _, e := range demoEmails {
		m[strings.ToLower(e)] = true
	}
	return &UserUsecase{users: users, demoEmail: m, now: func() time.Time { return time.Now().UTC() }}
}

var errDemoEmailNotVerified = domain.NewError(domain.KindForbidden, "email_not_verified", "メールアドレスの確認が済んでいません。届いたメールのリンクを開いてください")

var errNotRegistered = domain.NewError(domain.KindNotFound, "not_registered", "会員登録が済んでいません")

// Me は、ログインしている人の情報を返す。まだ users にいなければ not_registered。
func (u *UserUsecase) Me(ctx context.Context, id domain.AuthIdentity) (domain.User, error) {
	user, err := u.users.FindByFirebaseUID(ctx, id.FirebaseUID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, errNotRegistered
	}
	if err != nil {
		return domain.User{}, err
	}
	return u.syncDemo(ctx, user, id.EmailVerified)
}

// syncDemo は、テスト用の印を DEMO_EMAILS に合わせる（あとから加えた・外したアカウントにも効く）。
// メールアドレスの確認が済んでいない人には、印を付けない（確認していないアドレスは、本人のものとは限らない）。
func (u *UserUsecase) syncDemo(ctx context.Context, user domain.User, verified bool) (domain.User, error) {
	want := u.demoEmail[strings.ToLower(user.Email)]
	if user.IsDemo == want || (want && !verified) {
		return user, nil
	}
	if err := u.users.SetDemo(ctx, user.ID, want); err != nil {
		return domain.User{}, err
	}
	user.IsDemo = want
	return user, nil
}

// Register は、初回ログインのときに users を作る。すでにいれば何もせずに返す。
func (u *UserUsecase) Register(ctx context.Context, id domain.AuthIdentity, in RegisterInput) (domain.User, error) {
	if user, err := u.users.FindByFirebaseUID(ctx, id.FirebaseUID); err == nil {
		return u.syncDemo(ctx, user, id.EmailVerified)
	} else if !errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, err
	}
	// テスト用アカウントのアドレス（DEMO_EMAILS）は、メールアドレスの確認が済むまで登録できない。
	// テスト用アカウントは自動で購入し、住所・支払い方法も求められないので、確認していないアドレスで名乗らせない
	if u.demoEmail[strings.ToLower(id.Email)] && !id.EmailVerified {
		return domain.User{}, errDemoEmailNotVerified
	}
	if !in.AgreeTerms {
		return domain.User{}, domain.NewError(domain.KindBadRequest, "terms_not_agreed", "利用規約とプライバシーポリシーに同意してください")
	}
	personal, err := domain.NormalizePersonal(in.FamilyName, in.GivenName, in.FamilyKana, in.GivenKana, in.BirthDate, u.now())
	if err != nil {
		return domain.User{}, domain.NewError(domain.KindBadRequest, "invalid_personal", err.Error())
	}
	agreed := u.now()

	name := strings.TrimSpace(in.DisplayName)
	if name == "" {
		return domain.User{}, domain.NewError(domain.KindBadRequest, "invalid_display_name", "ニックネームを入力してください")
	}
	if utf8.RuneCountInString(name) > domain.MaxDisplayNameLength {
		return domain.User{}, domain.NewError(domain.KindBadRequest, "invalid_display_name", "ニックネームは50文字以内で入力してください")
	}

	user, err := u.users.Create(ctx, domain.User{
		FirebaseUID: id.FirebaseUID,
		Email:       id.Email,
		DisplayName: name,
		Role:        domain.RoleUser,
		IsDemo:      u.demoEmail[strings.ToLower(id.Email)],
		Personal:    personal,
		TermsAgreed: &agreed,
	})
	if errors.Is(err, domain.ErrDuplicate) {
		// 同時に2回呼ばれたとき。先に作られた方を返す
		return u.users.FindByFirebaseUID(ctx, id.FirebaseUID)
	}
	if err != nil {
		return domain.User{}, err
	}
	// メールでのお知らせは、登録のときに選んだとおりにする（既定は受け取る）
	if !in.EmailNotify {
		if err := u.users.SetEmailNotify(ctx, user.ID, false); err != nil {
			return domain.User{}, err
		}
		user.EmailNotify = false
	}
	return user, nil
}

// RegisterInput は会員登録の入力。氏名・フリガナ・生年月日は本人にだけ見せる。
type RegisterInput struct {
	DisplayName                                  string
	FamilyName, GivenName, FamilyKana, GivenKana string
	BirthDate                                    string // YYYY-MM-DD
	AgreeTerms                                   bool   // 利用規約とプライバシーポリシーに同意した
	EmailNotify                                  bool   // お知らせをメールでも受け取る
}

// SetPersonal は本人の情報（氏名・フリガナ・生年月日）を直す。
func (u *UserUsecase) SetPersonal(ctx context.Context, user domain.User, family, given, familyKana, givenKana, birth string) (domain.User, error) {
	p, err := domain.NormalizePersonal(family, given, familyKana, givenKana, birth, u.now())
	if err != nil {
		return domain.User{}, domain.NewError(domain.KindBadRequest, "invalid_personal", err.Error())
	}
	if err := u.users.SetPersonal(ctx, user.ID, p); err != nil {
		return domain.User{}, err
	}
	return u.users.FindByFirebaseUID(ctx, user.FirebaseUID)
}

var errBio = domain.NewError(domain.KindBadRequest, "invalid_bio", "ひとことは160文字以内で入力してください")

// UpdateProfile はニックネームとひとことを変える（nil は変えない）。
func (u *UserUsecase) UpdateProfile(ctx context.Context, user domain.User, displayName, bio *string) (domain.User, error) {
	var name, b *string
	if displayName != nil {
		n := strings.TrimSpace(*displayName)
		if n == "" || utf8.RuneCountInString(n) > domain.MaxDisplayNameLength {
			return domain.User{}, domain.NewError(domain.KindBadRequest, "invalid_display_name", "ニックネームは1〜50文字で入力してください")
		}
		name = &n
	}
	if bio != nil {
		x := strings.TrimSpace(*bio)
		if utf8.RuneCountInString(x) > domain.MaxBioLength {
			return domain.User{}, errBio
		}
		b = &x
	}
	if err := u.users.UpdateProfile(ctx, user.ID, name, b, nil); err != nil {
		return domain.User{}, err
	}
	return u.users.FindByID(ctx, user.ID)
}

// RatingSummary は、自分がもらった評価（公開されたもの）の平均（小数1桁。0件なら nil）と件数。
func (u *UserUsecase) RatingSummary(ctx context.Context, id uint64) (*float64, int, error) {
	avg, count, err := u.users.RatingSummary(ctx, id, domain.PublicBefore(u.now()))
	return domain.RatingAverage(avg, count), count, err
}

// Ratings は、自分がもらった評価（公開されたもの）の一覧。新しい順、最大50件。
func (u *UserUsecase) Ratings(ctx context.Context, user domain.User) ([]domain.ReceivedRating, error) {
	return u.users.ReceivedRatings(ctx, user.ID, domain.PublicBefore(u.now()), domain.MyRatingsLimit)
}

// CompletedTrades は、成立した取引の数（マイページに出す）。
func (u *UserUsecase) CompletedTrades(ctx context.Context, id uint64) (int, error) {
	return u.users.CompletedTrades(ctx, id)
}

// SetEmailNotify は、お知らせをメールでも送るかを変える。
func (u *UserUsecase) SetEmailNotify(ctx context.Context, user domain.User, on bool) (domain.User, error) {
	if err := u.users.SetEmailNotify(ctx, user.ID, on); err != nil {
		return domain.User{}, err
	}
	return u.users.FindByID(ctx, user.ID)
}

// SetNotifyLang は、お知らせのメールの言語を変える。
func (u *UserUsecase) SetNotifyLang(ctx context.Context, user domain.User, lang string) (domain.User, error) {
	l, ok := domain.ParseLang(lang)
	if !ok {
		return domain.User{}, domain.NewError(domain.KindBadRequest, "invalid_lang", "言語は ja か en を選んでください")
	}
	if err := u.users.SetNotifyLang(ctx, user.ID, l); err != nil {
		return domain.User{}, err
	}
	return u.users.FindByID(ctx, user.ID)
}

// SetAvatar はアイコン写真を変える（写真はアップロードの処理で JPEG に書き直してから保存する）。
func (u *UserUsecase) SetAvatar(ctx context.Context, user domain.User, objectName string) (domain.User, error) {
	if err := u.users.UpdateProfile(ctx, user.ID, nil, nil, &objectName); err != nil {
		return domain.User{}, err
	}
	return u.users.FindByID(ctx, user.ID)
}
