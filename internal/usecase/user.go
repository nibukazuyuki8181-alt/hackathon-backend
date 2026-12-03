package usecase

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// UserUsecase は、ログインした人の情報を扱う。
type UserUsecase struct {
	users     domain.UserRepository
	demoEmail map[string]bool
}

// NewUserUsecase を作る。demoEmails のメールアドレスで登録した人はテスト用アカウントにする。
func NewUserUsecase(users domain.UserRepository, demoEmails []string) *UserUsecase {
	m := make(map[string]bool, len(demoEmails))
	for _, e := range demoEmails {
		m[strings.ToLower(e)] = true
	}
	return &UserUsecase{users: users, demoEmail: m}
}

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
	return u.syncDemo(ctx, user)
}

// syncDemo は、テスト用の印を DEMO_EMAILS に合わせる（あとから加えた・外したアカウントにも効く）。
func (u *UserUsecase) syncDemo(ctx context.Context, user domain.User) (domain.User, error) {
	want := u.demoEmail[strings.ToLower(user.Email)]
	if user.IsDemo == want {
		return user, nil
	}
	if err := u.users.SetDemo(ctx, user.ID, want); err != nil {
		return domain.User{}, err
	}
	user.IsDemo = want
	return user, nil
}

// Register は、初回ログインのときに users を作る。すでにいれば何もせずに返す。
func (u *UserUsecase) Register(ctx context.Context, id domain.AuthIdentity, displayName string) (domain.User, error) {
	if user, err := u.users.FindByFirebaseUID(ctx, id.FirebaseUID); err == nil {
		return u.syncDemo(ctx, user)
	} else if !errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, err
	}

	name := strings.TrimSpace(displayName)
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
	})
	if errors.Is(err, domain.ErrDuplicate) {
		// 同時に2回呼ばれたとき。先に作られた方を返す
		return u.users.FindByFirebaseUID(ctx, id.FirebaseUID)
	}
	return user, err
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

// Stats は、成立した取引の数と、受けた評価の平均と数（マイページに出す）。
func (u *UserUsecase) Stats(ctx context.Context, id uint64) (trades int, avg float64, count int, err error) {
	if trades, err = u.users.CompletedTrades(ctx, id); err != nil {
		return
	}
	avg, count, err = u.users.RatingSummary(ctx, id)
	return
}

// SetEmailNotify は、お知らせをメールでも送るかを変える。
func (u *UserUsecase) SetEmailNotify(ctx context.Context, user domain.User, on bool) (domain.User, error) {
	if err := u.users.SetEmailNotify(ctx, user.ID, on); err != nil {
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
