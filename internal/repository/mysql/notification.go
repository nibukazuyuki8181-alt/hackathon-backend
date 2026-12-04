package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// NotificationRepository は domain.NotificationRepository の MySQL 実装。
type NotificationRepository struct {
	db *sql.DB
}

// NewNotificationRepository を作る。
func NewNotificationRepository(db *sql.DB) *NotificationRepository {
	return &NotificationRepository{db: db}
}

func scanNotification(row interface{ Scan(...any) error }) (domain.Notification, error) {
	var n domain.Notification
	var t string
	var ref sql.NullInt64
	var read, emailed sql.NullTime
	err := row.Scan(&n.ID, &n.UserID, &t, &ref, &read, &emailed, &n.CreatedAt)
	n.Type, n.RefID = domain.NotificationType(t), uint64(ref.Int64)
	if read.Valid {
		n.ReadAt = &read.Time
	}
	if emailed.Valid {
		n.EmailedAt = &emailed.Time
	}
	return n, err
}

const notificationColumns = `id, user_id, type, ref_id, read_at, emailed_at, created_at`

// List は新しい順に返す。
func (r *NotificationRepository) List(ctx context.Context, userID uint64, limit int) ([]domain.Notification, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+notificationColumns+` FROM notifications WHERE user_id = ? ORDER BY created_at DESC, id DESC LIMIT ?`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("list notifications: %w", err)
	}
	defer rows.Close()
	var out []domain.Notification
	for rows.Next() {
		n, err := scanNotification(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// Unread は未読の数。
func (r *NotificationRepository) Unread(ctx context.Context, userID uint64) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notifications WHERE user_id = ? AND read_at IS NULL`, userID).Scan(&n)
	return n, err
}

// MarkAllRead はすべて既読にする。
func (r *NotificationRepository) MarkAllRead(ctx context.Context, userID uint64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE notifications SET read_at = UTC_TIMESTAMP(3) WHERE user_id = ? AND read_at IS NULL`, userID)
	return err
}

// Find は1件。
func (r *NotificationRepository) Find(ctx context.Context, id uint64) (domain.Notification, error) {
	n, err := scanNotification(r.db.QueryRowContext(ctx, `SELECT `+notificationColumns+` FROM notifications WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return n, domain.ErrNotFound
	}
	return n, err
}

// MarkEmailed はメールを送ったことを記録する（二重送信の防止）。
func (r *NotificationRepository) MarkEmailed(ctx context.Context, id uint64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE notifications SET emailed_at = UTC_TIMESTAMP(3) WHERE id = ?`, id)
	return err
}
