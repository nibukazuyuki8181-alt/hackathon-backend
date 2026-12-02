package domain

import (
	"context"
	"time"
)

// Role は利用者の権限。
type Role string

const (
	RoleUser  Role = "user"
	RoleAdmin Role = "admin"
)

// MaxDisplayNameLength は表示名の最大の文字数。
const MaxDisplayNameLength = 50

// User は利用者。
type User struct {
	ID          uint64
	FirebaseUID string
	Email       string
	DisplayName string
	Role        Role
	IsDemo      bool // テスト用アカウント（自動承認、メールを送らない）
	CreatedAt   time.Time
}

// AuthIdentity は、IDトークンを検証して分かったログイン中の人。
type AuthIdentity struct {
	FirebaseUID string
	Email       string
}

// AuthVerifier は、Firebase の IDトークンを検証する。
type AuthVerifier interface {
	VerifyIDToken(ctx context.Context, token string) (AuthIdentity, error)
}

// UserRepository は users の読み書き。
type UserRepository interface {
	// FindByFirebaseUID は見つからなければ ErrNotFound を返す。
	FindByFirebaseUID(ctx context.Context, uid string) (User, error)
	// Create は firebase_uid が重複していれば ErrDuplicate を返す。
	Create(ctx context.Context, u User) (User, error)
	// MarkDemo はテスト用アカウントの印を付ける。
	MarkDemo(ctx context.Context, id uint64) error
}
