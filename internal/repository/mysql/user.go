package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// UserRepository は domain.UserRepository の MySQL 実装。
type UserRepository struct {
	db *sql.DB
}

// NewUserRepository を作る。
func NewUserRepository(db *sql.DB) *UserRepository { return &UserRepository{db: db} }

const userColumns = `id, firebase_uid, email, display_name, role, is_demo, created_at`

func scanUser(row interface{ Scan(...any) error }) (domain.User, error) {
	var u domain.User
	var role string
	err := row.Scan(&u.ID, &u.FirebaseUID, &u.Email, &u.DisplayName, &role, &u.IsDemo, &u.CreatedAt)
	u.Role = domain.Role(role)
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
		`INSERT INTO users (firebase_uid, email, display_name, role, is_demo) VALUES (?, ?, ?, ?, ?)`,
		u.FirebaseUID, u.Email, u.DisplayName, string(u.Role), u.IsDemo)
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

// MarkDemo はテスト用アカウントの印を付ける。
func (r *UserRepository) MarkDemo(ctx context.Context, id uint64) error {
	if _, err := r.db.ExecContext(ctx, `UPDATE users SET is_demo = TRUE WHERE id = ?`, id); err != nil {
		return fmt.Errorf("mark demo: %w", err)
	}
	return nil
}
