package handler

import (
	"context"
	"net/http"
	"strings"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type identityKey struct{}

var errUnauthorized = domain.NewError(domain.KindUnauthorized, "unauthorized", "ログインしてください")

// requireAuth は、Authorization: Bearer <Firebase の IDトークン> を検証し、
// ログインした人を context に入れる。検証できなければ 401 を返す。
func requireAuth(v domain.AuthVerifier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok || strings.TrimSpace(token) == "" {
				writeError(w, r, errUnauthorized)
				return
			}
			id, err := v.VerifyIDToken(r.Context(), strings.TrimSpace(token))
			if err != nil || id.FirebaseUID == "" {
				writeError(w, r, errUnauthorized)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, id)))
		})
	}
}

type userKey struct{}

var errEmailNotVerified = domain.NewError(domain.KindForbidden, "email_not_verified", "メールアドレスの確認が済んでいません。届いたメールのリンクを開いてください")

// requireUser は、requireAuth のあとに使い、users の行を context に入れる。
// 会員登録（POST /me）が済んでいなければ 404 not_registered を返す。
// requireVerified なら、メールアドレスの確認が済んでいない人は 403 email_not_verified にする。
func requireUser(users *usecase.UserUsecase, requireVerified bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := identityFrom(r.Context())
			if requireVerified && !id.EmailVerified {
				writeError(w, r, errEmailNotVerified)
				return
			}
			u, err := users.Me(r.Context(), id)
			if err != nil {
				writeError(w, r, err)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, u)))
		})
	}
}

// userFrom は、requireUser が入れたログイン中の利用者を取り出す。
func userFrom(ctx context.Context) domain.User {
	u, _ := ctx.Value(userKey{}).(domain.User)
	return u
}

// identityFrom は、requireAuth が入れたログイン中の人を取り出す。
func identityFrom(ctx context.Context) domain.AuthIdentity {
	id, _ := ctx.Value(identityKey{}).(domain.AuthIdentity)
	return id
}
