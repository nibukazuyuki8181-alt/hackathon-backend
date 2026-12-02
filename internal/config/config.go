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

	// DB の接続先。Cloud Run では INSTANCE_CONNECTION_NAME、ローカルでは DB_HOST を使う。
	DBUser                 string
	DBPassword             string
	DBName                 string
	DBHost                 string
	InstanceConnectionName string
	// MigrateOnStart が true なら、起動時に未適用のマイグレーションを当てる。
	MigrateOnStart bool

	// FirebaseProjectID は、IDトークンの検証先。
	FirebaseProjectID string
	// DemoEmails は、テスト用アカウントとして扱うメールアドレス（カンマ区切り）。
	DemoEmails []string
}

// Load は環境変数から設定値を読み込む。設定されていない値は既定値を使う。
func Load() Config {
	return Config{
		Port:           getEnv("PORT", "8080"),
		Env:            getEnv("APP_ENV", "local"),
		AllowedOrigins: splitList(getEnv("ALLOWED_ORIGINS", "http://localhost:5173")),

		DBUser:                 getEnv("DB_USER", "root"),
		DBPassword:             getEnv("DB_PASSWORD", "local"),
		DBName:                 getEnv("DB_NAME", "hackathon"),
		DBHost:                 getEnv("DB_HOST", "127.0.0.1:3306"),
		InstanceConnectionName: getEnv("INSTANCE_CONNECTION_NAME", ""),
		MigrateOnStart:         getEnv("MIGRATE_ON_START", "true") == "true",

		FirebaseProjectID: getEnv("FIREBASE_PROJECT_ID", "uttc-c10-nibu-kazuyuki-d46b34"),
		DemoEmails:        splitList(getEnv("DEMO_EMAILS", "")),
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
