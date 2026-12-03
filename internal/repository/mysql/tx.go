package mysql

import (
	"context"
	"database/sql"
	"fmt"
)

// inTx は fn を1つのトランザクションで実行する。fn がエラーを返せば取り消す。
func inTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// enqueueJob は jobs に1件積む（worker が取り出して実行する）。
func enqueueJob(ctx context.Context, tx *sql.Tx, jobType string, refID uint64) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO jobs (type, ref_id) VALUES (?, ?)`, jobType, refID); err != nil {
		return fmt.Errorf("enqueue %s: %w", jobType, err)
	}
	return nil
}

// enqueueJobAfter は、after 後に実行する job を積む。
func enqueueJobAfter(ctx context.Context, tx *sql.Tx, jobType string, refID uint64, afterMicros int64) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO jobs (type, ref_id, run_after) VALUES (?, ?, UTC_TIMESTAMP(3) + INTERVAL ? MICROSECOND)`, jobType, refID, afterMicros); err != nil {
		return fmt.Errorf("enqueue %s: %w", jobType, err)
	}
	return nil
}

// notify は、お知らせを作り、メールを送る job を積む（状態の変更と同じトランザクションの中で呼ぶ）。
// テスト用アカウントにはメールを送らない。
func notify(ctx context.Context, tx *sql.Tx, userID uint64, typ string, refID uint64) error {
	res, err := tx.ExecContext(ctx, `INSERT INTO notifications (user_id, type, ref_id) VALUES (?, ?, ?)`, userID, typ, refID)
	if err != nil {
		return fmt.Errorf("notify: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	var demo bool
	if err := tx.QueryRowContext(ctx, `SELECT is_demo FROM users WHERE id = ?`, userID).Scan(&demo); err != nil {
		return fmt.Errorf("notify user: %w", err)
	}
	if demo {
		return nil
	}
	return enqueueJob(ctx, tx, "send_email", uint64(id))
}

// notifyBoth は、交渉の両方の当事者にお知らせを作る。
func notifyBoth(ctx context.Context, tx *sql.Tx, negID uint64, typ string) error {
	var buyer, seller uint64
	if err := tx.QueryRowContext(ctx, `SELECT buyer_id, seller_id FROM negotiations WHERE id = ?`, negID).Scan(&buyer, &seller); err != nil {
		return fmt.Errorf("notify both: %w", err)
	}
	if err := notify(ctx, tx, buyer, typ, negID); err != nil {
		return err
	}
	return notify(ctx, tx, seller, typ, negID)
}

// openConversation は、金額がまとまった交渉の会話を作る（すでにあれば何もしない）。
func openConversation(ctx context.Context, tx *sql.Tx, negID uint64) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO conversations (negotiation_id, buyer_id, seller_id)
		SELECT id, buyer_id, seller_id FROM negotiations WHERE id = ?
		ON DUPLICATE KEY UPDATE negotiation_id = negotiation_id`, negID); err != nil {
		return fmt.Errorf("open conversation: %w", err)
	}
	return nil
}

// forgetJudgements は、交渉に進まなかった組み合わせの判定を消す。
// 条件や金額を変えたあと、前に「不一致」だった相手とも、もう一度判定し直せるようにする。
func forgetJudgements(ctx context.Context, tx *sql.Tx, col string, id uint64) error {
	if _, err := tx.ExecContext(ctx, `DELETE m FROM matches m WHERE m.`+col+` = ?
		AND NOT EXISTS (SELECT 1 FROM negotiations n WHERE n.match_id = m.id)`, id); err != nil {
		return fmt.Errorf("forget judgements: %w", err)
	}
	return nil
}
