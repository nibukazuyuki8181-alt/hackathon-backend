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

// syncDemo は、DEMO_EMAILS にあとから加えたアカウントにもテスト用の印を付ける。
func (u *UserUsecase) syncDemo(ctx context.Context, user domain.User) (domain.User, error) {
	if user.IsDemo || !u.demoEmail[strings.ToLower(user.Email)] {
		return user, nil
	}
	if err := u.users.MarkDemo(ctx, user.ID); err != nil {
		return domain.User{}, err
	}
	user.IsDemo = true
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
