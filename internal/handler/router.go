// Package handler は HTTP の入出力を担当する。業務のルールはここに書かず、usecase を呼ぶ。
package handler

import (
	"net/http"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

// Deps は、ルーターが使う依存。組み立ては cmd/server で行う。
type Deps struct {
	// AllowedOrigins は、ブラウザからの呼び出しを許可するフロントエンドのURL。
	AllowedOrigins []string
	Auth           domain.AuthVerifier
	Users          *usecase.UserUsecase
}

// NewRouter は、アプリのすべての HTTP ルートを登録したハンドラーを返す。
func NewRouter(d Deps) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", health)

	if d.Auth != nil && d.Users != nil {
		auth := requireAuth(d.Auth)
		me := &meHandler{users: d.Users}
		mux.Handle("GET /me", auth(http.HandlerFunc(me.get)))
		mux.Handle("POST /me", auth(http.HandlerFunc(me.register)))
	}

	return cors(d.AllowedOrigins, mux)
}

// health は、サーバーが動いていることを返す。Cloud Run の動作確認に使う。
func health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
