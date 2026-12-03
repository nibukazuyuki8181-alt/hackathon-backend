package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// UserRepository は domain.UserRepository の MySQL 実装。
type UserRepository struct {
	db *sql.DB
}

// NewUserRepository を作る。
func NewUserRepository(db *sql.DB) *UserRepository { return &UserRepository{db: db} }

const userColumns = `id, firebase_uid, email, display_name, bio, avatar_object, email_notify, notify_lang, role, is_demo, created_at,
	family_name, given_name, family_kana, given_kana, birth_date, terms_agreed_at`

func scanUser(row interface{ Scan(...any) error }) (domain.User, error) {
	var u domain.User
	var role, lang string
	var bio, avatar, fn, gn, fk, gk sql.NullString
	var birth, agreed sql.NullTime
	err := row.Scan(&u.ID, &u.FirebaseUID, &u.Email, &u.DisplayName, &bio, &avatar, &u.EmailNotify, &lang, &role, &u.IsDemo, &u.CreatedAt,
		&fn, &gn, &fk, &gk, &birth, &agreed)
	u.Role, u.Bio, u.AvatarName, u.NotifyLang = domain.Role(role), bio.String, avatar.String, domain.Lang(lang)
	u.Personal = domain.Personal{FamilyName: fn.String, GivenName: gn.String, FamilyKana: fk.String, GivenKana: gk.String}
	if birth.Valid {
		d := birth.Time
		u.Personal.BirthDate = &d
	}
	if agreed.Valid {
		a := agreed.Time
		u.TermsAgreed = &a
	}
	return u, err
}

// FindByFirebaseUID は firebase_uid で探す。
func (r *UserRepository) FindByFirebaseUID(ctx context.Context, uid string) (domain.User, error) {
	u, err := scanUser(r.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE firebase_uid = ?`, uid))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("find user: %w", err)
	}
	return u, nil
}

// Create は users に1行足す。
func (r *UserRepository) Create(ctx context.Context, u domain.User) (domain.User, error) {
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO users (firebase_uid, email, display_name, role, is_demo,
			family_name, given_name, family_kana, given_kana, birth_date, terms_agreed_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.FirebaseUID, u.Email, u.DisplayName, string(u.Role), u.IsDemo,
		nullString(u.Personal.FamilyName), nullString(u.Personal.GivenName), nullString(u.Personal.FamilyKana), nullString(u.Personal.GivenKana),
		u.Personal.BirthDate, u.TermsAgreed)
	if isDuplicate(err) {
		return domain.User{}, domain.ErrDuplicate
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("create user: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.User{}, fmt.Errorf("create user: %w", err)
	}
	created, err := scanUser(r.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
	if err != nil {
		return domain.User{}, fmt.Errorf("reload user: %w", err)
	}
	return created, nil
}

// FindByEmail はメールアドレスで探す（デモ用データの入れ直しで、テスト用アカウントを見つけるため）。
func (r *UserRepository) FindByEmail(ctx context.Context, email string) (domain.User, error) {
	u, err := scanUser(r.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE email = ? ORDER BY id LIMIT 1`, email))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("find user by email: %w", err)
	}
	return u, nil
}

// SetDemo はテスト用アカウントの印を付ける・外す。
func (r *UserRepository) SetDemo(ctx context.Context, id uint64, demo bool) error {
	if _, err := r.db.ExecContext(ctx, `UPDATE users SET is_demo = ? WHERE id = ?`, demo, id); err != nil {
		return fmt.Errorf("mark demo: %w", err)
	}
	return nil
}

// FindByID は id で探す。
func (r *UserRepository) FindByID(ctx context.Context, id uint64) (domain.User, error) {
	u, err := scanUser(r.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("find user: %w", err)
	}
	return u, nil
}

// UpdateProfile はニックネーム・ひとこと・アイコンを変える。
func (r *UserRepository) UpdateProfile(ctx context.Context, id uint64, displayName, bio, avatarName *string) error {
	var sets []string
	var args []any
	if displayName != nil {
		sets, args = append(sets, "display_name = ?"), append(args, *displayName)
	}
	if bio != nil {
		sets, args = append(sets, "bio = ?"), append(args, nullString(*bio))
	}
	if avatarName != nil {
		sets, args = append(sets, "avatar_object = ?"), append(args, nullString(*avatarName))
	}
	if len(sets) == 0 {
		return nil
	}
	_, err := r.db.ExecContext(ctx, "UPDATE users SET "+strings.Join(sets, ", ")+" WHERE id = ?", append(args, id)...)
	return err
}

// SetPersonal は、本人の情報を変える。
func (r *UserRepository) SetPersonal(ctx context.Context, id uint64, p domain.Personal) error {
	if _, err := r.db.ExecContext(ctx, `UPDATE users SET family_name = ?, given_name = ?, family_kana = ?, given_kana = ?, birth_date = ? WHERE id = ?`,
		p.FamilyName, p.GivenName, p.FamilyKana, p.GivenKana, p.BirthDate, id); err != nil {
		return fmt.Errorf("set personal: %w", err)
	}
	return nil
}

// SetEmailNotify は、お知らせをメールでも送るかを変える。
func (r *UserRepository) SetEmailNotify(ctx context.Context, id uint64, on bool) error {
	if _, err := r.db.ExecContext(ctx, `UPDATE users SET email_notify = ? WHERE id = ?`, on, id); err != nil {
		return fmt.Errorf("set email notify: %w", err)
	}
	return nil
}

// SetNotifyLang は、お知らせのメールの言語を変える。
func (r *UserRepository) SetNotifyLang(ctx context.Context, id uint64, lang domain.Lang) error {
	if _, err := r.db.ExecContext(ctx, `UPDATE users SET notify_lang = ? WHERE id = ?`, string(lang), id); err != nil {
		return fmt.Errorf("set notify lang: %w", err)
	}
	return nil
}

// RatingSummary は、受けた評価の平均と数。
func (r *UserRepository) RatingSummary(ctx context.Context, id uint64) (float64, int, error) {
	var avg sql.NullFloat64
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT AVG(stars), COUNT(*) FROM ratings WHERE ratee_id = ?`, id).Scan(&avg, &n); err != nil {
		return 0, 0, fmt.Errorf("rating summary: %w", err)
	}
	return avg.Float64, n, nil
}

// CompletedTrades は、成立した取引の数。
func (r *UserRepository) CompletedTrades(ctx context.Context, id uint64) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders WHERE buyer_id = ? OR seller_id = ?`, id, id).Scan(&n)
	return n, err
}
