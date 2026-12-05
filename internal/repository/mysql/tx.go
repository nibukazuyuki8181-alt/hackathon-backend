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

// openConversation は、金額がまとまった交渉の会話を作る（すでにあれば何もしない）。
func openConversation(ctx context.Context, tx *sql.Tx, negID uint64) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO conversations (negotiation_id, buyer_id, seller_id)
		SELECT id, buyer_id, seller_id FROM negotiations WHERE id = ?
		ON DUPLICATE KEY UPDATE negotiation_id = negotiation_id`, negID); err != nil {
		return fmt.Errorf("open conversation: %w", err)
	}
	return nil
}

// reopenItem は、売れた出品（取引が取り消された）を募集中に戻し、止めた打診の受け付けも戻して、相手を探し直す job を積む。
// 状態が違う（削除された など）なら何もしない。
func reopenItem(ctx context.Context, tx *sql.Tx, itemID uint64) error {
	res, err := tx.ExecContext(ctx, `UPDATE items SET status = 'active', accept_offers = TRUE, version = version + 1 WHERE id = ? AND status = 'sold'`, itemID)
	if err != nil {
		return fmt.Errorf("reopen item: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	return enqueueJob(ctx, tx, string(domain.JobMatchItem), itemID)
}

// reopenIntent は、見つかった探しもの（取引が取り消された）を募集中に戻し、相手を探し直す job を積む。
func reopenIntent(ctx context.Context, tx *sql.Tx, intentID uint64) error {
	res, err := tx.ExecContext(ctx, `UPDATE purchase_intents SET status = 'active' WHERE id = ? AND status = 'fulfilled'`, intentID)
	if err != nil {
		return fmt.Errorf("reopen intent: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	return enqueueJob(ctx, tx, string(domain.JobMatchIntent), intentID)
}

// rematchItem は、出品が募集中（打診を受け付けている）なら、空いた枠で次の相手を探す job を積む。
func rematchItem(ctx context.Context, tx *sql.Tx, itemID uint64) error {
	var ok bool
	if err := tx.QueryRowContext(ctx, `SELECT status = 'active' AND accept_offers = TRUE FROM items WHERE id = ?`, itemID).Scan(&ok); err != nil {
		return fmt.Errorf("rematch item: %w", err)
	}
	if !ok {
		return nil
	}
	return enqueueJob(ctx, tx, string(domain.JobMatchItem), itemID)
}

// rematchIntent は、探しものが募集中なら、空いた枠で次の候補を探す job を積む。
func rematchIntent(ctx context.Context, tx *sql.Tx, intentID uint64) error {
	var ok bool
	if err := tx.QueryRowContext(ctx, `SELECT status = 'active' FROM purchase_intents WHERE id = ?`, intentID).Scan(&ok); err != nil {
		return fmt.Errorf("rematch intent: %w", err)
	}
	if !ok {
		return nil
	}
	return enqueueJob(ctx, tx, string(domain.JobMatchIntent), intentID)
}

// release は、終わった交渉の組み合わせを閉じ（もうマッチングしない）、空いた枠で、出品と探しものがそれぞれ次の相手を探す job を積む。
// 不成立・見送り・期限切れで使う。出品・探しものの状態は変えない（交渉は複数の相手と同時に進めるので、状態では排他しない）。
// 削除された・止めている側には job を積まない。
func release(ctx context.Context, tx *sql.Tx, negID uint64) error {
	var itemID, intentID uint64
	if err := tx.QueryRowContext(ctx, `SELECT n.item_id, m.purchase_intent_id FROM negotiations n JOIN matches m ON m.id = n.match_id WHERE n.id = ?`, negID).Scan(&itemID, &intentID); err != nil {
		return fmt.Errorf("release: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE matches m JOIN negotiations n ON n.match_id = m.id SET m.status = 'closed' WHERE n.id = ?`, negID); err != nil {
		return err
	}
	if err := rematchItem(ctx, tx, itemID); err != nil {
		return err
	}
	return rematchIntent(ctx, tx, intentID)
}

// notifySellerEnded は、交渉が終わったことを出品者に知らせる。その出品に、ほかの進行中の交渉が残っているなら知らせない
// （1つの出品が複数の購入希望者と同時に交渉するので、1人ずつの結果は知らせない。出品者に見せるのは人数だけ）。
// 交渉の状態を変えたあとに呼ぶ。
func notifySellerEnded(ctx context.Context, tx *sql.Tx, negID uint64, typ domain.NotificationType) error {
	var seller uint64
	var others int
	if err := tx.QueryRowContext(ctx, `SELECT n.seller_id,
		(SELECT COUNT(*) FROM negotiations o WHERE o.item_id = n.item_id AND o.id <> n.id AND o.status IN ('running','agreed'))
		FROM negotiations n WHERE n.id = ?`, negID).Scan(&seller, &others); err != nil {
		return fmt.Errorf("notify seller: %w", err)
	}
	if others > 0 {
		return nil
	}
	return notify(ctx, tx, seller, string(typ), negID)
}

// notifyEnded は、交渉が終わったことを両方に知らせる（購入者には必ず。出品者には notifySellerEnded の決まりで）。
func notifyEnded(ctx context.Context, tx *sql.Tx, negID uint64, typ domain.NotificationType) error {
	var buyer uint64
	if err := tx.QueryRowContext(ctx, `SELECT buyer_id FROM negotiations WHERE id = ?`, negID).Scan(&buyer); err != nil {
		return fmt.Errorf("notify ended: %w", err)
	}
	if err := notify(ctx, tx, buyer, string(typ), negID); err != nil {
		return err
	}
	return notifySellerEnded(ctx, tx, negID, typ)
}

// endOptions は、進行中の交渉をまとめて取り消すときの決まり。
type endOptions struct {
	// keepPair が true なら、組み合わせを閉じない（条件を変えた・止めたとき）。あとで判定し直して、同じ相手ともう一度交渉できる。
	// false なら閉じる（削除・売り切れ・ほかの商品を買った）。もうマッチングしない。
	keepPair bool
	// buyerNotice は、購入者に出すお知らせ（空なら出さない）。agreedOnly なら、金額がまとまっていた購入者にだけ出す。
	buyerNotice domain.NotificationType
	agreedOnly  bool
	// sellerNotice は、出品者に出すお知らせ（空なら出さない。ほかの進行中の交渉が残っている出品には出さない）。
	sellerNotice domain.NotificationType
	// rematchItems / rematchIntents は、空いた枠で、相手側の出品・探しものに次の相手を探させるか。
	rematchItems, rematchIntents bool
}

// endNegotiations は、where に合う進行中（running / agreed）の交渉をすべて取り消す（cancelled）。
// where は交渉を選ぶ条件（n＝negotiations と m＝matches を使える）。交渉の行は ID の順にロックする
// （行のロックは、いつも 出品 → 探しもの → 交渉 の順に取る）。取り消した数を返す。
func endNegotiations(ctx context.Context, tx *sql.Tx, where string, args []any, o endOptions) (int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT n.id, n.status, n.item_id, m.purchase_intent_id, n.buyer_id FROM negotiations n JOIN matches m ON m.id = n.match_id
		WHERE `+where+` AND n.status IN ('running','agreed') ORDER BY n.id FOR UPDATE OF n`, args...)
	if err != nil {
		return 0, fmt.Errorf("open negotiations: %w", err)
	}
	type open struct {
		negID, itemID, intentID, buyer uint64
		status                         string
	}
	var list []open
	for rows.Next() {
		var x open
		if err := rows.Scan(&x.negID, &x.status, &x.itemID, &x.intentID, &x.buyer); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	// 先に全部の状態を変える（出品者に知らせるかどうかを、残りの進行中の交渉の数で決めるため）
	for _, x := range list {
		if _, err := tx.ExecContext(ctx, `UPDATE negotiations SET status = 'cancelled', next_turn = NULL, expires_at = NULL,
			last_activity_at = UTC_TIMESTAMP(3) WHERE id = ?`, x.negID); err != nil {
			return 0, fmt.Errorf("cancel negotiation: %w", err)
		}
		if !o.keepPair {
			if _, err := tx.ExecContext(ctx, `UPDATE matches m JOIN negotiations n ON n.match_id = m.id SET m.status = 'closed' WHERE n.id = ?`, x.negID); err != nil {
				return 0, fmt.Errorf("close match: %w", err)
			}
		}
	}
	items, intents, sellers := map[uint64]bool{}, map[uint64]bool{}, map[uint64]bool{}
	for _, x := range list {
		if o.buyerNotice != "" && (!o.agreedOnly || x.status == string(domain.NegAgreed)) {
			if err := notify(ctx, tx, x.buyer, string(o.buyerNotice), x.negID); err != nil {
				return 0, err
			}
		}
		// 出品者には、出品ごとに1回だけ（その出品の進行中の交渉がすべてなくなったときだけ）
		if o.sellerNotice != "" && !sellers[x.itemID] {
			sellers[x.itemID] = true
			if err := notifySellerEnded(ctx, tx, x.negID, o.sellerNotice); err != nil {
				return 0, err
			}
		}
		if o.rematchItems && !items[x.itemID] {
			items[x.itemID] = true
			if err := rematchItem(ctx, tx, x.itemID); err != nil {
				return 0, err
			}
		}
		if o.rematchIntents && !intents[x.intentID] {
			intents[x.intentID] = true
			if err := rematchIntent(ctx, tx, x.intentID); err != nil {
				return 0, err
			}
		}
	}
	return len(list), nil
}

// forgetJudgements は、交渉に進まなかった組み合わせの判定を消す。
// 条件や金額を変えたあと、前に「不一致」だった相手とも、もう一度判定し直せるようにする。
func forgetJudgements(ctx context.Context, tx *sql.Tx, col string, id uint64) error {
	if _, err := tx.ExecContext(ctx, `DELETE m FROM matches m WHERE m.`+col+` = ?
		AND NOT EXISTS (SELECT 1 FROM negotiations n WHERE n.match_id = m.id)`, id); err != nil {
		return fmt.Errorf("forget judgements: %w", err)
	}
	// 条件を変えた・止めたために取り消してあった組み合わせ（交渉の記録があるので消せない）が、そのあとの判定し直しで
	// 「不一致」「金額が重ならない」になっていたら、もう一度判定し直せるように戻す（判定は StoredJudgement では使い直されない）
	if _, err := tx.ExecContext(ctx, `UPDATE matches m SET m.status = 'possible' WHERE m.`+col+` = ? AND m.status IN ('no_match','no_overlap')
		AND EXISTS (SELECT 1 FROM negotiations n WHERE n.match_id = m.id AND n.status = 'cancelled')`, id); err != nil {
		return fmt.Errorf("reset suspended judgements: %w", err)
	}
	return nil
}
