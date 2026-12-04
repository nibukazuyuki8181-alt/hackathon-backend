package mysql

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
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

// reopenItem は、出品が from の状態（negotiating / sold）なら募集中に戻し、別の相手を探し直す job を積む。
// 状態が違う（削除された・ほかで売れた など）なら何もしない。
func reopenItem(ctx context.Context, tx *sql.Tx, itemID uint64, from domain.ItemStatus) error {
	q := `UPDATE items SET status = 'active', version = version + 1 WHERE id = ? AND status = ?`
	if from == domain.ItemSold {
		// 売れたときに止めた打診の受け付けも戻す
		q = `UPDATE items SET status = 'active', accept_offers = TRUE, version = version + 1 WHERE id = ? AND status = ?`
	}
	res, err := tx.ExecContext(ctx, q, itemID, string(from))
	if err != nil {
		return fmt.Errorf("reopen item: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	return enqueueJob(ctx, tx, string(domain.JobMatchItem), itemID)
}

// reopenIntent は、探しものが from の状態（negotiating / fulfilled）なら募集中に戻し、別の相手を探し直す job を積む。
func reopenIntent(ctx context.Context, tx *sql.Tx, intentID uint64, from domain.IntentStatus) error {
	res, err := tx.ExecContext(ctx, `UPDATE purchase_intents SET status = 'active' WHERE id = ? AND status = ?`, intentID, string(from))
	if err != nil {
		return fmt.Errorf("reopen intent: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	return enqueueJob(ctx, tx, string(domain.JobMatchIntent), intentID)
}

// release は、終わった交渉の組み合わせを閉じ、出品と探しものを募集中に戻して、それぞれ別の相手を探し直す job を積む。
// 相手を募集中に戻す処理はここにまとめる（不成立・見送り・期限切れ・出品や探しものの削除）。
// すでに削除された側は戻さない（job も積まない）。
func release(ctx context.Context, tx *sql.Tx, negID uint64) error {
	var itemID, intentID uint64
	if err := tx.QueryRowContext(ctx, `SELECT n.item_id, m.purchase_intent_id FROM negotiations n JOIN matches m ON m.id = n.match_id WHERE n.id = ?`, negID).Scan(&itemID, &intentID); err != nil {
		return fmt.Errorf("release: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE matches m JOIN negotiations n ON n.match_id = m.id SET m.status = 'closed' WHERE n.id = ?`, negID); err != nil {
		return err
	}
	if err := reopenItem(ctx, tx, itemID, domain.ItemNegotiating); err != nil {
		return err
	}
	return reopenIntent(ctx, tx, intentID, domain.IntentNegotiating)
}

// cancelOpenNegotiations は、出品か探しものが削除されたとき、進行中（running / agreed）の交渉を取り消して、
// 置き去りになる相手に知らせ、相手を募集中に戻して探し直させる。
// where は交渉を選ぶ条件（n と m を使える）、partnerCol は知らせる相手（n.buyer_id か n.seller_id）。
func cancelOpenNegotiations(ctx context.Context, tx *sql.Tx, where string, id uint64, partnerCol string) error {
	rows, err := tx.QueryContext(ctx, `SELECT n.id, `+partnerCol+` FROM negotiations n JOIN matches m ON m.id = n.match_id
		WHERE `+where+` AND n.status IN ('running','agreed') FOR UPDATE`, id)
	if err != nil {
		return fmt.Errorf("open negotiations: %w", err)
	}
	type open struct{ negID, partner uint64 }
	var list []open
	for rows.Next() {
		var o open
		if err := rows.Scan(&o.negID, &o.partner); err != nil {
			rows.Close()
			return err
		}
		list = append(list, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, o := range list {
		if _, err := tx.ExecContext(ctx, `UPDATE negotiations SET status = 'cancelled', next_turn = NULL, expires_at = NULL,
			last_activity_at = UTC_TIMESTAMP(3) WHERE id = ?`, o.negID); err != nil {
			return fmt.Errorf("cancel negotiation: %w", err)
		}
		// 相手には「まとまりませんでした。引き続き相手を探しています」と知らせる（削除した理由は知らせない）
		if err := notify(ctx, tx, o.partner, string(domain.NotifyFailed), o.negID); err != nil {
			return err
		}
		if err := release(ctx, tx, o.negID); err != nil {
			return err
		}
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
