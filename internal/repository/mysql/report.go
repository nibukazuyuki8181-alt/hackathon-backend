package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// ReportRepository は domain.ReportRepository の MySQL 実装。
type ReportRepository struct {
	db *sql.DB
}

// NewReportRepository を作る。
func NewReportRepository(db *sql.DB) *ReportRepository { return &ReportRepository{db: db} }

// Parties は、対象（取引・交渉・会話）の当事者。
func (r *ReportRepository) Parties(ctx context.Context, target domain.ReportTarget, id uint64) (uint64, uint64, error) {
	table := map[domain.ReportTarget]string{domain.ReportOrder: "orders", domain.ReportNegotiation: "negotiations", domain.ReportConversation: "conversations"}[target]
	if table == "" {
		return 0, 0, domain.ErrNotFound
	}
	var buyer, seller uint64
	err := r.db.QueryRowContext(ctx, `SELECT buyer_id, seller_id FROM `+table+` WHERE id = ?`, id).Scan(&buyer, &seller)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, domain.ErrNotFound
	}
	if err != nil {
		return 0, 0, fmt.Errorf("report parties: %w", err)
	}
	return buyer, seller, nil
}

// Create は通報を記録する。blockUserID があれば、その相手を避ける設定に入れ、2人の間で進行中の交渉を不成立にする。
func (r *ReportRepository) Create(ctx context.Context, rep domain.Report, blockUserID uint64) (uint64, error) {
	var id uint64
	err := inTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO reports (reporter_id, target_type, target_id, reason_code, note) VALUES (?, ?, ?, ?, ?)`,
			rep.ReporterID, string(rep.TargetType), rep.TargetID, rep.ReasonCode, nullString(rep.Note))
		if err != nil {
			return fmt.Errorf("insert report: %w", err)
		}
		n, err := res.LastInsertId()
		if err != nil {
			return err
		}
		id = uint64(n)
		if blockUserID == 0 || blockUserID == rep.ReporterID {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_blocks (blocker_id, blocked_id) VALUES (?, ?)
			ON DUPLICATE KEY UPDATE blocker_id = blocker_id`, rep.ReporterID, blockUserID); err != nil {
			return fmt.Errorf("insert block: %w", err)
		}
		// 2人の間で進行中（相談中・購入者の承認待ち）の交渉は、不成立にして双方を募集中に戻す。
		// お知らせは「まとまりませんでした」と同じ。避けられたことは相手に伝えない
		rows, err := tx.QueryContext(ctx, `SELECT id FROM negotiations
			WHERE ((buyer_id = ? AND seller_id = ?) OR (buyer_id = ? AND seller_id = ?)) AND status IN ('running','agreed') ORDER BY id FOR UPDATE`,
			rep.ReporterID, blockUserID, blockUserID, rep.ReporterID)
		if err != nil {
			return fmt.Errorf("open negotiations with blocked user: %w", err)
		}
		var negs []uint64
		for rows.Next() {
			var negID uint64
			if err := rows.Scan(&negID); err != nil {
				rows.Close()
				return err
			}
			negs = append(negs, negID)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, negID := range negs {
			if _, err := tx.ExecContext(ctx, `UPDATE negotiations SET status = 'failed', next_turn = NULL, expires_at = NULL,
				last_activity_at = UTC_TIMESTAMP(3) WHERE id = ?`, negID); err != nil {
				return fmt.Errorf("fail negotiation: %w", err)
			}
			if err := notifyEnded(ctx, tx, negID, domain.NotifyFailed); err != nil {
				return err
			}
			if err := release(ctx, tx, negID); err != nil {
				return err
			}
		}
		return nil
	})
	return id, err
}
