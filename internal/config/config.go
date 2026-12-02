// Package config は、環境変数から設定値を読み込む。
// 設定値はここに集め、既定値もここで決める（docs/変更が効く構成.md）。
package config

import (
	"os"
	"strings"
)

// Config はアプリ全体の設定値。
type Config struct {
	// Port は HTTP サーバーが待ち受けるポート。Cloud Run は PORT を渡してくる。
	Port string
	// Env は実行環境（local / production）。
	Env string
	// AllowedOrigins は、ブラウザからの呼び出しを許可するフロントエンドのURL（CORS）。
	// ALLOWED_ORIGINS にカンマ区切りで指定する。
	AllowedOrigins []string
}

// Load は環境変数から設定値を読み込む。設定されていない値は既定値を使う。
func Load() Config {
	return Config{
		Port:           getEnv("PORT", "8080"),
		Env:            getEnv("APP_ENV", "local"),
		AllowedOrigins: splitList(getEnv("ALLOWED_ORIGINS", "http://localhost:5173")),
	}
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func splitList(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, strings.TrimRight(v, "/"))
		}
	}
	return out
}
