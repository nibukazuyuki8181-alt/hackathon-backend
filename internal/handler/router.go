// Package handler は HTTP の入出力を担当する。業務のルールはここに書かず、usecase を呼ぶ。
package handler

import (
	"encoding/json"
	"net/http"
)

// NewRouter は、アプリのすべての HTTP ルートを登録したハンドラーを返す。
// allowedOrigins は、ブラウザからの呼び出しを許可するフロントエンドのURL。
func NewRouter(allowedOrigins []string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", health)
	return cors(allowedOrigins, mux)
}

// health は、サーバーが動いていることを返す。Cloud Run の動作確認に使う。
func health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
