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
	Bio         string // ひとこと（160文字まで。相手にも見せる）
	AvatarName  string // アイコン写真の保存先（Cloud Storage のオブジェクト名）。空ならなし
	Role        Role
	IsDemo      bool       // テスト用アカウント（自動承認、メールを送らない）
	EmailNotify bool       // お知らせをメールでも送るか（アプリ内のお知らせは常に届く）
	NotifyLang  Lang       // お知らせのメールの言語
	Personal    Personal   // 本人の情報（本人にだけ見せる）
	TermsAgreed *time.Time // 利用規約・プライバシーポリシーに同意した日時
	CreatedAt   time.Time
}

// AuthIdentity は、IDトークンを検証して分かったログイン中の人。
type AuthIdentity struct {
	FirebaseUID   string
	Email         string
	EmailVerified bool // メールアドレスの確認が済んでいる（Firebase のトークンの email_verified）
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
	// SetDemo はテスト用アカウントの印を付ける・外す。
	SetDemo(ctx context.Context, id uint64, demo bool) error
	// FindByID は見つからなければ ErrNotFound。
	FindByID(ctx context.Context, id uint64) (User, error)
	// UpdateProfile はニックネーム・ひとこと・アイコンを変える（nil は変えない）。
	UpdateProfile(ctx context.Context, id uint64, displayName, bio, avatarName *string) error
	// SetPersonal は、本人の情報を変える。
	SetPersonal(ctx context.Context, id uint64, p Personal) error
	// SetEmailNotify は、お知らせをメールでも送るかを変える。
	SetEmailNotify(ctx context.Context, id uint64, on bool) error
	// SetNotifyLang は、お知らせのメールの言語を変える。
	SetNotifyLang(ctx context.Context, id uint64, lang Lang) error
	// RatingSummary は、もらった評価のうち公開されたものの平均と件数。
	// 公開されたもの＝その取引で両方が評価したか、受け取りが publicBefore より前（受け付けが終わった）。
	RatingSummary(ctx context.Context, id uint64, publicBefore time.Time) (avg float64, count int, err error)
	// ReceivedRatings は、もらった評価のうち公開されたものを新しい順に最大 limit 件。
	ReceivedRatings(ctx context.Context, id uint64, publicBefore time.Time, limit int) ([]ReceivedRating, error)
	// CompletedTrades は、成立した取引の数（購入と売却の合計）。
	CompletedTrades(ctx context.Context, id uint64) (int, error)
}

// MaxBioLength はひとことの最大の文字数。
const MaxBioLength = 160

// PublicProfile は、取引の相手に見せてよいプロフィール（メールアドレスは入れない）。
type PublicProfile struct {
	DisplayName     string
	Bio             string
	AvatarName      string
	CompletedTrades int
	RatingAvg       *float64         // もらった評価（公開されたもの）の平均。小数1桁。0件なら nil
	RatingCount     int              // もらった評価（公開されたもの）の件数
	RecentRatings   []ReceivedRating // 公開された評価の新しい順5件
}

// Lang は、お知らせのメールの言語。
type Lang string

const (
	LangJa Lang = "ja"
	LangEn Lang = "en"
)

// ParseLang は、知らない言語なら ok=false。
func ParseLang(s string) (Lang, bool) {
	switch Lang(s) {
	case LangJa, LangEn:
		return Lang(s), true
	}
	return "", false
}
