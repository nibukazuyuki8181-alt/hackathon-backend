package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// AIUsageRepository は domain.AIUsageRepository の MySQL 実装。
type AIUsageRepository struct {
	db *sql.DB
}

// NewAIUsageRepository を作る。
func NewAIUsageRepository(db *sql.DB) *AIUsageRepository { return &AIUsageRepository{db: db} }

// Increment は、その日の回数を1つ増やして、増やしたあとの回数を返す。
func (r *AIUsageRepository) Increment(ctx context.Context, userID uint64, kind domain.AIUsageKind, day time.Time) (int, error) {
	var n int
	err := inTx(ctx, r.db, func(tx *sql.Tx) error {
		d := day.UTC().Format("2006-01-02")
		if _, err := tx.ExecContext(ctx, `INSERT INTO ai_usage (user_id, kind, day, count) VALUES (?, ?, ?, 1)
			ON DUPLICATE KEY UPDATE count = count + 1`, userID, string(kind), d); err != nil {
			return fmt.Errorf("count ai usage: %w", err)
		}
		return tx.QueryRowContext(ctx, `SELECT count FROM ai_usage WHERE user_id = ? AND kind = ? AND day = ?`, userID, string(kind), d).Scan(&n)
	})
	return n, err
}
