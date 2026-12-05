package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// ReviewRepository は domain.ReviewRepository の MySQL 実装。
type ReviewRepository struct {
	db *sql.DB
}

// NewReviewRepository を作る。
func NewReviewRepository(db *sql.DB) *ReviewRepository { return &ReviewRepository{db: db} }

// Approve は購入者の承認＝購入。見ていた金額といまの合意金額を、行をロックした中で比べてから取引を作る。
// 同じ商品を複数の人が同時に交渉しているので、買えるのは、いちばん早く購入した人（出品の行のロックを先に取れた人）。
// ほかの購入とロックの順が食い違ってデッドロックで取り消されたときは、やり直す（やり直した側は「売り切れ」などの決まった答えになる）。
func (r *ReviewRepository) Approve(ctx context.Context, negID uint64, expectedPrice uint32, requireProfile bool, shipDeadline time.Time) (uint64, error) {
	var orderID uint64
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if orderID, err = r.approve(ctx, negID, expectedPrice, requireProfile, shipDeadline); !isDeadlock(err) {
			break
		}
	}
	return orderID, err
}

func (r *ReviewRepository) approve(ctx context.Context, negID uint64, expectedPrice uint32, requireProfile bool, shipDeadline time.Time) (uint64, error) {
	var orderID uint64
	err := inTx(ctx, r.db, func(tx *sql.Tx) error {
		// 出品と探しものは、交渉が始まったあとは変わらないので、ロックなしで先に読む
		var itemID, intentID uint64
		if err := tx.QueryRowContext(ctx, `SELECT n.item_id, m.purchase_intent_id FROM negotiations n JOIN matches m ON m.id = n.match_id WHERE n.id = ?`, negID).
			Scan(&itemID, &intentID); err != nil {
			return fmt.Errorf("find negotiation: %w", err)
		}
		// 行のロックは、いつも 出品 → 探しもの → 交渉 の順で取る。
		// 二重購入の防止: 出品の行をロックして、まだ売れていないことを確かめる（orders.live_item_id は UNIQUE）。
		// 同じ商品を同時に買おうとした人は、ここで順番を待つ（先に取れた人が買える）
		var itemStatus, shipMethod, shipPayer string
		var minPrice sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT status, shipping_method, shipping_payer, min_price FROM items WHERE id = ? FOR UPDATE`, itemID).
			Scan(&itemStatus, &shipMethod, &shipPayer, &minPrice); err != nil {
			return fmt.Errorf("lock item: %w", err)
		}
		var lockedIntent uint64
		if err := tx.QueryRowContext(ctx, `SELECT id FROM purchase_intents WHERE id = ? FOR UPDATE`, intentID).Scan(&lockedIntent); err != nil {
			return fmt.Errorf("lock intent: %w", err)
		}
		var status string
		var buyerID, sellerID uint64
		var price sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT status, buyer_id, seller_id, agreed_price FROM negotiations WHERE id = ? FOR UPDATE`, negID).
			Scan(&status, &buyerID, &sellerID, &price); err != nil {
			return fmt.Errorf("lock negotiation: %w", err)
		}
		// 購入が確定したときの購入者の支払い方法と住所を、取引に写し取る
		var payMethod, payLabel sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT payment_method, payment_label FROM users WHERE id = ?`, buyerID).Scan(&payMethod, &payLabel); err != nil {
			return fmt.Errorf("buyer payment: %w", err)
		}
		addr, err := addressTx(ctx, tx, buyerID)
		if err != nil {
			return err
		}
		check := domain.PurchaseCheck{Status: domain.NegotiationStatus(status), ExpectedPrice: expectedPrice, RequireProfile: requireProfile,
			HasAddress: addr != nil, HasPayment: payMethod.Valid && payMethod.String != "", ItemStatus: domain.ItemStatus(itemStatus)}
		if price.Valid {
			p := uint32(price.Int64)
			check.AgreedPrice = &p
		}
		if minPrice.Valid {
			p := uint32(minPrice.Int64)
			check.MinPrice = &p
		}
		if err := check.Err(); err != nil {
			return err
		}
		if addr == nil && !requireProfile {
			// 相手役（デモ用）の買い手は住所を登録していない。出品者の発送の画面に見本の送り先を出す
			demo := domain.DemoAddress()
			addr = &demo
		}
		var shipTo any
		if addr != nil {
			b, _ := json.Marshal(addr)
			shipTo = b
		}
		// 手数料・配送の条件も、購入が確定したときのものを写し取る。支払いはモック（実際の請求はしない）。
		// 代金は運営が預かり（held）、購入者が受け取ると出品者の売上になる
		fee, profit := domain.SalesFee(uint32(price.Int64))
		o, err := tx.ExecContext(ctx, `INSERT INTO orders (item_id, buyer_id, seller_id, price, fee, profit, shipping_method, shipping_payer,
			payment_method, payment_label, payment_status, paid_at, payout_status, ship_deadline, ship_to, negotiation_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'paid', UTC_TIMESTAMP(3), 'held', ?, ?, ?)`,
			itemID, buyerID, sellerID, price.Int64, fee, profit, shipMethod, shipPayer, payMethod, payLabel, shipDeadline.UTC(), shipTo, negID)
		if isDuplicate(err) {
			return domain.ErrAlreadySold
		}
		if err != nil {
			return fmt.Errorf("insert order: %w", err)
		}
		id, err := o.LastInsertId()
		if err != nil {
			return err
		}
		orderID = uint64(id)
		// 会話は金額がまとまった時点で作ってある。取引に結び付ける（なければ作る）
		if _, err := tx.ExecContext(ctx, `INSERT INTO conversations (negotiation_id, order_id, buyer_id, seller_id) VALUES (?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE order_id = VALUES(order_id)`, negID, orderID, buyerID, sellerID); err != nil {
			return fmt.Errorf("link conversation: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE negotiations SET status = 'completed', expires_at = NULL,
			buyer_approved_at = UTC_TIMESTAMP(3), seller_approved_at = COALESCE(seller_approved_at, UTC_TIMESTAMP(3)),
			last_activity_at = UTC_TIMESTAMP(3) WHERE id = ?`, negID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE items SET status = 'sold', accept_offers = FALSE, version = version + 1 WHERE id = ?`, itemID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE purchase_intents SET status = 'fulfilled' WHERE id = ?`, intentID); err != nil {
			return err
		}
		// 同じ商品の、ほかの進行中の交渉は「売り切れ」で終える。金額がまとまっていた購入者には「売り切れました」と知らせ、
		// その探しものは、空いた枠で次の候補を探す。出品者には、1人ずつの結果は知らせない
		if _, err := endNegotiations(ctx, tx, "n.item_id = ? AND n.id <> ?", []any{itemID, negID},
			endOptions{buyerNotice: domain.NotifySoldOut, agreedOnly: true, reason: domain.EndSoldOut, rematchIntents: true}); err != nil {
			return err
		}
		// 買った探しものの、ほかの進行中の交渉も終える（1つの探しもので買うのは1つ）。その商品は、空いた枠でほかの相手を探し続ける。
		// その出品者には知らせない（金額がまとまったこと自体を知らないので、「まとまりませんでした」は唐突）
		if _, err := endNegotiations(ctx, tx, "m.purchase_intent_id = ? AND n.id <> ?", []any{intentID, negID},
			endOptions{reason: domain.EndBoughtOther, rematchItems: true}); err != nil {
			return err
		}
		// 出品者に「売れました。発送してください」（ここで初めて、売れた金額が分かる）、購入者に「購入しました」
		if err := notify(ctx, tx, sellerID, string(domain.NotifySold), orderID); err != nil {
			return err
		}
		return notify(ctx, tx, buyerID, string(domain.NotifyPurchased), orderID)
	})
	if err != nil {
		return 0, err
	}
	return orderID, nil
}

// endAgreed は、agreed の交渉を status にして、空いた枠で出品と探しものがそれぞれ次の相手を探すようにする。
// onlyIfExpired があれば、期限を過ぎているときだけ。期限前なら ok=false と、いまの期限を返す。
func (r *ReviewRepository) endAgreed(ctx context.Context, negID uint64, status string, onlyIfExpired *time.Time) (bool, *time.Time, error) {
	ok := false
	var notYet *time.Time
	err := inTx(ctx, r.db, func(tx *sql.Tx) error {
		var cur string
		var expires sql.NullTime
		if err := tx.QueryRowContext(ctx, `SELECT status, expires_at FROM negotiations WHERE id = ? FOR UPDATE`, negID).Scan(&cur, &expires); err != nil {
			return fmt.Errorf("lock negotiation: %w", err)
		}
		if cur != string(domain.NegAgreed) {
			return nil
		}
		if onlyIfExpired != nil && (!expires.Valid || expires.Time.After(*onlyIfExpired)) {
			if expires.Valid {
				t := expires.Time
				notYet = &t
			}
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE negotiations SET status = ?, expires_at = NULL, last_activity_at = UTC_TIMESTAMP(3) WHERE id = ?`, status, negID); err != nil {
			return err
		}
		ok = true
		typ := domain.NotifyDeclined
		if status == string(domain.NegExpired) {
			typ = domain.NotifyExpired
		}
		if err := notifyEnded(ctx, tx, negID, typ); err != nil {
			return err
		}
		return release(ctx, tx, negID)
	})
	return ok, notYet, err
}

// Decline は見送り。
func (r *ReviewRepository) Decline(ctx context.Context, negID uint64) error {
	ok, _, err := r.endAgreed(ctx, negID, string(domain.NegDeclined), nil)
	if err == nil && !ok {
		return domain.ErrConflict
	}
	return err
}

// Expire は期限切れ（3日ルール）。期限前なら、いまの期限を返す。
func (r *ReviewRepository) Expire(ctx context.Context, negID uint64, now time.Time) (bool, *time.Time, error) {
	return r.endAgreed(ctx, negID, string(domain.NegExpired), &now)
}

// OverdueAgreed は、期限を過ぎたのに agreed のままの交渉。
func (r *ReviewRepository) OverdueAgreed(ctx context.Context, now time.Time, limit int) ([]uint64, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id FROM negotiations WHERE status = 'agreed' AND expires_at IS NOT NULL AND expires_at <= ?
		ORDER BY expires_at LIMIT ?`, now.UTC(), limit)
	if err != nil {
		return nil, fmt.Errorf("overdue negotiations: %w", err)
	}
	defer rows.Close()
	var ids []uint64
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// Approvals は承認の有無と、確かめられなかった項目。
func (r *ReviewRepository) Approvals(ctx context.Context, negID uint64) (bool, bool, []string, error) {
	var bAt, sAt sql.NullTime
	var keys []byte
	err := r.db.QueryRowContext(ctx, `SELECT n.buyer_approved_at, n.seller_approved_at, m.unconfirmed_keys FROM negotiations n JOIN matches m ON m.id = n.match_id WHERE n.id = ?`, negID).
		Scan(&bAt, &sAt, &keys)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil, domain.ErrNotFound
	}
	if err != nil {
		return false, false, nil, err
	}
	var unconfirmed []string
	_ = json.Unmarshal(keys, &unconfirmed)
	return bAt.Valid, sAt.Valid, unconfirmed, nil
}

// ListOrders は、その人の取引（購入と売却）を新しい順に返す。
func (r *ReviewRepository) ListOrders(ctx context.Context, userID uint64) ([]domain.Order, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT o.id, o.item_id, o.buyer_id, o.seller_id, o.price, o.negotiation_id, o.status, o.created_at, o.shipped_at, o.payout_status, c.id, i.name,
		       COALESCE((SELECT object_name FROM item_images im WHERE im.item_id = i.id ORDER BY sort_order LIMIT 1), '')
		FROM orders o JOIN items i ON i.id = o.item_id JOIN conversations c ON c.order_id = o.id
		WHERE o.buyer_id = ? OR o.seller_id = ? ORDER BY o.created_at DESC, o.id DESC`, userID, userID)
	if err != nil {
		return nil, fmt.Errorf("list orders: %w", err)
	}
	defer rows.Close()
	var out []domain.Order
	for rows.Next() {
		var o domain.Order
		var status, payout string
		var shipped sql.NullTime
		if err := rows.Scan(&o.ID, &o.ItemID, &o.BuyerID, &o.SellerID, &o.Price, &o.NegotiationID, &status, &o.CreatedAt, &shipped, &payout, &o.ConversationID, &o.ItemName, &o.ItemImage); err != nil {
			return nil, err
		}
		o.Status, o.PayoutStatus = domain.OrderStatus(status), domain.PayoutStatus(payout)
		if shipped.Valid {
			o.ShippedAt = &shipped.Time
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// Ship は「発送した」にして、購入者に知らせる。受け取りの確認がなくても自動で完了する日時を残し、その時刻に動く仕事を積む。
func (r *ReviewRepository) Ship(ctx context.Context, orderID, sellerID uint64, autoCompleteAt time.Time) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE orders SET status = 'shipped', shipped_at = UTC_TIMESTAMP(3), auto_complete_at = ?
			WHERE id = ? AND seller_id = ? AND status = 'awaiting_shipment'`, autoCompleteAt.UTC(), orderID, sellerID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return domain.ErrConflict
		}
		var buyer uint64
		if err := tx.QueryRowContext(ctx, `SELECT buyer_id FROM orders WHERE id = ?`, orderID).Scan(&buyer); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO jobs (type, ref_id, run_after) VALUES (?, ?, ?)`,
			string(domain.JobAutoCompleteOrder), orderID, autoCompleteAt.UTC()); err != nil {
			return fmt.Errorf("enqueue auto complete: %w", err)
		}
		return notify(ctx, tx, buyer, string(domain.NotifyShipped), orderID)
	})
}

// FindOrderByNegotiation は、交渉から成立した取引。
func (r *ReviewRepository) FindOrderByNegotiation(ctx context.Context, negotiationID uint64) (domain.Order, error) {
	var o domain.Order
	err := r.db.QueryRowContext(ctx, `SELECT id, buyer_id, seller_id FROM orders WHERE negotiation_id = ?`, negotiationID).Scan(&o.ID, &o.BuyerID, &o.SellerID)
	if errors.Is(err, sql.ErrNoRows) {
		return o, domain.ErrNotFound
	}
	return o, err
}
