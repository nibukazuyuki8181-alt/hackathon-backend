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

// Approve は承認を記録し、そろったら取引を成立させる。
func (r *ReviewRepository) Approve(ctx context.Context, negID uint64, side domain.Side) (domain.ApproveResult, error) {
	var res domain.ApproveResult
	err := inTx(ctx, r.db, func(tx *sql.Tx) error {
		var status string
		var itemID, intentID, buyerID, sellerID uint64
		var price sql.NullInt64
		var bAt, sAt sql.NullTime
		if err := tx.QueryRowContext(ctx, `SELECT n.status, n.item_id, m.purchase_intent_id, n.buyer_id, n.seller_id, n.agreed_price, n.buyer_approved_at, n.seller_approved_at
			FROM negotiations n JOIN matches m ON m.id = n.match_id WHERE n.id = ? FOR UPDATE`, negID).
			Scan(&status, &itemID, &intentID, &buyerID, &sellerID, &price, &bAt, &sAt); err != nil {
			return fmt.Errorf("lock negotiation: %w", err)
		}
		if status != string(domain.NegAgreed) || !price.Valid {
			return domain.ErrConflict
		}
		col := "buyer_approved_at"
		if side == domain.SideSeller {
			col = "seller_approved_at"
		}
		if _, err := tx.ExecContext(ctx, "UPDATE negotiations SET "+col+" = COALESCE("+col+", UTC_TIMESTAMP(3)), last_activity_at = UTC_TIMESTAMP(3) WHERE id = ?", negID); err != nil {
			return err
		}
		both := (bAt.Valid || side == domain.SideBuyer) && (sAt.Valid || side == domain.SideSeller)
		if !both {
			return nil
		}
		// 二重購入の防止: 出品の行をロックして、まだ売れていないことを確かめる（orders.item_id は UNIQUE）
		var itemStatus, shipMethod, shipPayer string
		if err := tx.QueryRowContext(ctx, `SELECT status, shipping_method, shipping_payer FROM items WHERE id = ? FOR UPDATE`, itemID).Scan(&itemStatus, &shipMethod, &shipPayer); err != nil {
			return fmt.Errorf("lock item: %w", err)
		}
		if itemStatus == string(domain.ItemSold) || itemStatus == string(domain.ItemDeleted) {
			return domain.ErrConflict
		}
		// 購入が確定したときの手数料・配送の条件・購入者の支払い方法と住所を、取引に写し取る
		fee, profit := domain.SalesFee(uint32(price.Int64))
		var payMethod, payLabel sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT payment_method, payment_label FROM users WHERE id = ?`, buyerID).Scan(&payMethod, &payLabel); err != nil {
			return fmt.Errorf("buyer payment: %w", err)
		}
		var shipTo any
		if a, err := addressTx(ctx, tx, buyerID); err != nil {
			return err
		} else if a != nil {
			b, _ := json.Marshal(a)
			shipTo = b
		}
		o, err := tx.ExecContext(ctx, `INSERT INTO orders (item_id, buyer_id, seller_id, price, fee, profit, shipping_method, shipping_payer,
			payment_method, payment_label, ship_to, negotiation_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			itemID, buyerID, sellerID, price.Int64, fee, profit, shipMethod, shipPayer, payMethod, payLabel, shipTo, negID)
		if isDuplicate(err) {
			return domain.ErrConflict
		}
		if err != nil {
			return fmt.Errorf("insert order: %w", err)
		}
		orderID, err := o.LastInsertId()
		if err != nil {
			return err
		}
		// 会話は金額がまとまった時点で作ってある。取引に結び付ける（なければ作る）
		if _, err := tx.ExecContext(ctx, `INSERT INTO conversations (negotiation_id, order_id, buyer_id, seller_id) VALUES (?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE order_id = VALUES(order_id)`, negID, orderID, buyerID, sellerID); err != nil {
			return fmt.Errorf("link conversation: %w", err)
		}
		for _, q := range []string{
			`UPDATE negotiations SET status = 'completed', expires_at = NULL WHERE id = ?`,
		} {
			if _, err := tx.ExecContext(ctx, q, negID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE items SET status = 'sold', accept_offers = FALSE, version = version + 1 WHERE id = ?`, itemID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE purchase_intents SET status = 'fulfilled' WHERE id = ?`, intentID); err != nil {
			return err
		}
		res = domain.ApproveResult{Completed: true, OrderID: uint64(orderID)}
		return notifyBoth(ctx, tx, negID, string(domain.NotifyCompleted))
	})
	return res, err
}

// endAgreed は、agreed の交渉を status にして両方を募集中に戻す。
func (r *ReviewRepository) endAgreed(ctx context.Context, negID uint64, status string, onlyIfExpired *time.Time) (bool, error) {
	ok := false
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
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE negotiations SET status = ?, last_activity_at = UTC_TIMESTAMP(3) WHERE id = ?`, status, negID); err != nil {
			return err
		}
		ok = true
		typ := domain.NotifyDeclined
		if status == string(domain.NegExpired) {
			typ = domain.NotifyExpired
		}
		if err := notifyBoth(ctx, tx, negID, string(typ)); err != nil {
			return err
		}
		return release(ctx, tx, negID)
	})
	return ok, err
}

// Decline は見送り。
func (r *ReviewRepository) Decline(ctx context.Context, negID uint64) error {
	ok, err := r.endAgreed(ctx, negID, string(domain.NegDeclined), nil)
	if err == nil && !ok {
		return domain.ErrConflict
	}
	return err
}

// Expire は期限切れ（3日ルール）。
func (r *ReviewRepository) Expire(ctx context.Context, negID uint64, now time.Time) (bool, error) {
	return r.endAgreed(ctx, negID, string(domain.NegExpired), &now)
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
		SELECT o.id, o.item_id, o.buyer_id, o.seller_id, o.price, o.negotiation_id, o.status, o.created_at, o.shipped_at, c.id, i.name,
		       COALESCE((SELECT object_name FROM item_images im WHERE im.item_id = i.id ORDER BY sort_order LIMIT 1), ''),
		       (SELECT stars FROM ratings rt WHERE rt.order_id = o.id AND rt.rater_id = ?)
		FROM orders o JOIN items i ON i.id = o.item_id JOIN conversations c ON c.order_id = o.id
		WHERE o.buyer_id = ? OR o.seller_id = ? ORDER BY o.created_at DESC, o.id DESC`, userID, userID, userID)
	if err != nil {
		return nil, fmt.Errorf("list orders: %w", err)
	}
	defer rows.Close()
	var out []domain.Order
	for rows.Next() {
		var o domain.Order
		var status string
		var shipped sql.NullTime
		var stars sql.NullInt16
		if err := rows.Scan(&o.ID, &o.ItemID, &o.BuyerID, &o.SellerID, &o.Price, &o.NegotiationID, &status, &o.CreatedAt, &shipped, &o.ConversationID, &o.ItemName, &o.ItemImage, &stars); err != nil {
			return nil, err
		}
		if stars.Valid {
			s := uint8(stars.Int16)
			o.MyStars = &s
		}
		o.Status = domain.OrderStatus(status)
		if shipped.Valid {
			o.ShippedAt = &shipped.Time
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// Ship は「発送した」にして、購入者に知らせる。
func (r *ReviewRepository) Ship(ctx context.Context, orderID, sellerID uint64) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE orders SET status = 'shipped', shipped_at = UTC_TIMESTAMP(3) WHERE id = ? AND seller_id = ? AND status = 'awaiting_shipment'`, orderID, sellerID)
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
		return notify(ctx, tx, buyer, string(domain.NotifyShipped), orderID)
	})
}

// Rate は、取引の当事者が相手を評価する。
func (r *ReviewRepository) Rate(ctx context.Context, orderID, raterID uint64, stars uint8, comment string) error {
	var buyer, seller uint64
	var status string
	err := r.db.QueryRowContext(ctx, `SELECT buyer_id, seller_id, status FROM orders WHERE id = ?`, orderID).Scan(&buyer, &seller, &status)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && raterID != buyer && raterID != seller) {
		return domain.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("find order: %w", err)
	}
	// 評価は、購入者が受け取ったあと
	if status != string(domain.OrderDelivered) {
		return domain.ErrConflict
	}
	ratee := seller
	if raterID == seller {
		ratee = buyer
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO ratings (order_id, rater_id, ratee_id, stars, comment) VALUES (?, ?, ?, ?, ?)`,
		orderID, raterID, ratee, stars, nullString(comment))
	if isDuplicate(err) {
		return domain.ErrConflict
	}
	if err != nil {
		return fmt.Errorf("insert rating: %w", err)
	}
	return nil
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

// ChangePrice は、まとまった金額を出品者が変える。
func (r *ReviewRepository) ChangePrice(ctx context.Context, negID uint64, price uint32) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		var status string
		var buyer uint64
		if err := tx.QueryRowContext(ctx, `SELECT status, buyer_id FROM negotiations WHERE id = ? FOR UPDATE`, negID).Scan(&status, &buyer); err != nil {
			return fmt.Errorf("lock negotiation: %w", err)
		}
		if status != string(domain.NegAgreed) {
			return domain.ErrConflict
		}
		if _, err := tx.ExecContext(ctx, `UPDATE negotiations SET agreed_price = ?, seller_approved_at = UTC_TIMESTAMP(3), buyer_approved_at = NULL,
			last_activity_at = UTC_TIMESTAMP(3) WHERE id = ?`, price, negID); err != nil {
			return fmt.Errorf("change price: %w", err)
		}
		// 記録だけ残す（交渉係の経過には入れない）
		if _, err := tx.ExecContext(ctx, `INSERT INTO negotiation_messages (negotiation_id, role, action, price) VALUES (?, 'seller_user', 'counteroffer', ?)`, negID, price); err != nil {
			return fmt.Errorf("record price change: %w", err)
		}
		return notify(ctx, tx, buyer, string(domain.NotifyPriceChanged), negID)
	})
}

// PriceChanged は、まとまったあとに出品者が金額を変えたか。
func (r *ReviewRepository) PriceChanged(ctx context.Context, negID uint64) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM negotiation_messages WHERE negotiation_id = ? AND role = 'seller_user' AND action = 'counteroffer'
		AND id > (SELECT COALESCE(MAX(id), 0) FROM negotiation_messages WHERE negotiation_id = ? AND role IN ('buyer_agent','seller_agent'))`, negID, negID).Scan(&n)
	return n > 0, err
}
