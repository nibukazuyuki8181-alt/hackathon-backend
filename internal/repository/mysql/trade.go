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

// TradeRepository は domain.TradeRepository の MySQL 実装。
type TradeRepository struct {
	db *sql.DB
}

// NewTradeRepository を作る。
func NewTradeRepository(db *sql.DB) *TradeRepository { return &TradeRepository{db: db} }

type queryRower interface {
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

func addressOf(ctx context.Context, q queryRower, userID uint64) (*domain.Address, error) {
	var a domain.Address
	var building sql.NullString
	err := q.QueryRowContext(ctx, `SELECT recipient_name, postal_code, prefecture, city, street, building, phone FROM user_addresses WHERE user_id = ?`, userID).
		Scan(&a.RecipientName, &a.PostalCode, &a.Prefecture, &a.City, &a.Street, &building, &a.Phone)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("address: %w", err)
	}
	a.Building = building.String
	return &a, nil
}

func addressTx(ctx context.Context, tx *sql.Tx, userID uint64) (*domain.Address, error) {
	return addressOf(ctx, tx, userID)
}

// Address は住所（なければ nil）。
func (r *TradeRepository) Address(ctx context.Context, userID uint64) (*domain.Address, error) {
	return addressOf(ctx, r.db, userID)
}

// SetAddress は住所を登録する（あれば書き換える）。
func (r *TradeRepository) SetAddress(ctx context.Context, userID uint64, a domain.Address) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO user_addresses (user_id, recipient_name, postal_code, prefecture, city, street, building, phone)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE recipient_name = VALUES(recipient_name), postal_code = VALUES(postal_code), prefecture = VALUES(prefecture),
			city = VALUES(city), street = VALUES(street), building = VALUES(building), phone = VALUES(phone)`,
		userID, a.RecipientName, a.PostalCode, a.Prefecture, a.City, a.Street, nullString(a.Building), a.Phone)
	if err != nil {
		return fmt.Errorf("set address: %w", err)
	}
	return nil
}

// Payment は支払い方法（なければ空）。
func (r *TradeRepository) Payment(ctx context.Context, userID uint64) (domain.PaymentMethod, string, error) {
	var m, l sql.NullString
	if err := r.db.QueryRowContext(ctx, `SELECT payment_method, payment_label FROM users WHERE id = ?`, userID).Scan(&m, &l); err != nil {
		return "", "", fmt.Errorf("payment: %w", err)
	}
	return domain.PaymentMethod(m.String), l.String, nil
}

// SetPayment は支払い方法を登録する。
func (r *TradeRepository) SetPayment(ctx context.Context, userID uint64, m domain.PaymentMethod, label string) error {
	if _, err := r.db.ExecContext(ctx, `UPDATE users SET payment_method = ?, payment_label = ? WHERE id = ?`, string(m), label, userID); err != nil {
		return fmt.Errorf("set payment: %w", err)
	}
	return nil
}

// FindOrder は取引1件（商品名・先頭の写真・会話も）。
func (r *TradeRepository) FindOrder(ctx context.Context, id uint64) (domain.Order, error) {
	var o domain.Order
	var status, method, payer string
	var payLabel, reason sql.NullString
	var shipTo []byte
	var shipped, delivered, reqAt, cancelled, paid, refunded, shipBy, autoAt sql.NullTime
	var payStatus, payout string
	var reasonCode sql.NullString
	var reqBy sql.NullString
	var conv sql.NullInt64
	err := r.db.QueryRowContext(ctx, `
		SELECT o.id, o.item_id, o.buyer_id, o.seller_id, o.price, o.fee, o.profit, o.shipping_method, o.shipping_payer, o.payment_label, o.ship_to,
		       o.negotiation_id, o.status, o.created_at, o.shipped_at, o.delivered_at, o.cancel_requested_by, o.cancel_reason, o.cancel_requested_at, o.cancelled_at,
		       o.payment_status, o.paid_at, o.refunded_at, o.payout_status, o.ship_deadline, o.auto_complete_at, o.cancel_reason_code,
		       (SELECT c.id FROM conversations c WHERE c.order_id = o.id), i.name,
		       COALESCE((SELECT object_name FROM item_images im WHERE im.item_id = i.id ORDER BY sort_order LIMIT 1), '')
		FROM orders o JOIN items i ON i.id = o.item_id WHERE o.id = ?`, id).
		Scan(&o.ID, &o.ItemID, &o.BuyerID, &o.SellerID, &o.Price, &o.Fee, &o.Profit, &method, &payer, &payLabel, &shipTo,
			&o.NegotiationID, &status, &o.CreatedAt, &shipped, &delivered, &reqBy, &reason, &reqAt, &cancelled, &payStatus, &paid, &refunded, &payout, &shipBy, &autoAt, &reasonCode, &conv, &o.ItemName, &o.ItemImage)
	if errors.Is(err, sql.ErrNoRows) {
		return o, domain.ErrNotFound
	}
	if err != nil {
		return o, fmt.Errorf("find order: %w", err)
	}
	o.Status, o.ShippingMethod, o.ShippingPayer, o.PaymentLabel, o.CancelReason = domain.OrderStatus(status), domain.ShippingMethod(method), domain.ShippingPayer(payer), payLabel.String, reason.String
	o.ConversationID = uint64(conv.Int64)
	if len(shipTo) > 0 {
		var a domain.Address
		if json.Unmarshal(shipTo, &a) == nil {
			o.ShipTo = &a
		}
	}
	tp := func(t sql.NullTime) *time.Time {
		if !t.Valid {
			return nil
		}
		v := t.Time
		return &v
	}
	o.ShippedAt, o.DeliveredAt, o.CancelRequestedAt, o.CancelledAt = tp(shipped), tp(delivered), tp(reqAt), tp(cancelled)
	o.PaymentStatus, o.PaidAt, o.RefundedAt = domain.PaymentStatus(payStatus), tp(paid), tp(refunded)
	o.PayoutStatus, o.ShipDeadline, o.AutoCompleteAt = domain.PayoutStatus(payout), tp(shipBy), tp(autoAt)
	o.CancelReasonCode = domain.CancelReasonCode(reasonCode.String) // 申請が断られる・受け取ると消える。成立したら残る
	if reqBy.Valid {
		s := domain.Side(reqBy.String)
		o.CancelRequestedBy = &s
	}
	return o, nil
}

// Receive は、購入者が受け取った。
func (r *TradeRepository) Receive(ctx context.Context, orderID, buyerID uint64) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		// 受け取りで、預かっていた代金は出品者の売上になる
		res, err := tx.ExecContext(ctx, `UPDATE orders SET status = 'delivered', delivered_at = UTC_TIMESTAMP(3), payout_status = 'released',
			cancel_requested_by = NULL, cancel_reason = NULL, cancel_reason_code = NULL, cancel_requested_at = NULL
			WHERE id = ? AND buyer_id = ? AND status = 'shipped'`, orderID, buyerID)
		if err != nil {
			return fmt.Errorf("receive: %w", err)
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return domain.ErrConflict
		}
		var seller uint64
		if err := tx.QueryRowContext(ctx, `SELECT seller_id FROM orders WHERE id = ?`, orderID).Scan(&seller); err != nil {
			return err
		}
		return notify(ctx, tx, seller, string(domain.NotifyDelivered), orderID)
	})
}

// AutoComplete は、発送済みで取り消しの申請が出ていない取引を、受け取り済みにする（自動完了）。双方に知らせる。
func (r *TradeRepository) AutoComplete(ctx context.Context, orderID uint64) (bool, error) {
	ok := false
	err := inTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE orders SET status = 'delivered', delivered_at = UTC_TIMESTAMP(3), payout_status = 'released'
			WHERE id = ? AND status = 'shipped' AND cancel_requested_by IS NULL`, orderID)
		if err != nil {
			return fmt.Errorf("auto complete: %w", err)
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return nil
		}
		ok = true
		var buyer, seller uint64
		if err := tx.QueryRowContext(ctx, `SELECT buyer_id, seller_id FROM orders WHERE id = ?`, orderID).Scan(&buyer, &seller); err != nil {
			return err
		}
		if err := notify(ctx, tx, seller, string(domain.NotifyDelivered), orderID); err != nil {
			return err
		}
		return notify(ctx, tx, buyer, string(domain.NotifyDelivered), orderID)
	})
	return ok, err
}

// cancelOrder は、取引を取り消す: 返金済みにし（決済はモック）、商品と探しものをまた相手を探す状態に戻して、探し直す。
// 発送のあとの取り消しでは、品物はまだ購入者の手元にあるので、商品は売却の打診を止めた状態で戻す（12/8。
// 品物が戻ってから、出品者が商品の画面で再開する）。取引の行をロックした中で呼ぶ。
func cancelOrder(ctx context.Context, tx *sql.Tx, orderID, itemID, negID uint64) error {
	var status string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM orders WHERE id = ?`, orderID).Scan(&status); err != nil {
		return fmt.Errorf("order status: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE orders SET status = 'cancelled', cancelled_at = UTC_TIMESTAMP(3),
		payment_status = 'refunded', refunded_at = UTC_TIMESTAMP(3), payout_status = 'refunded' WHERE id = ?`, orderID); err != nil {
		return fmt.Errorf("cancel order: %w", err)
	}
	var intentID uint64
	if err := tx.QueryRowContext(ctx, `SELECT m.purchase_intent_id FROM negotiations n JOIN matches m ON m.id = n.match_id WHERE n.id = ?`, negID).Scan(&intentID); err != nil {
		return err
	}
	// 戻したものにだけ、探し直しの job を積む
	if err := reopenItem(ctx, tx, itemID, status != string(domain.OrderShipped)); err != nil {
		return err
	}
	return reopenIntent(ctx, tx, intentID)
}

// settleCancel は、出ている申請どおりに取り消しを成立させ、双方に知らせる。取引の行をロックした中で呼ぶ。
func settleCancel(ctx context.Context, tx *sql.Tx, orderID, itemID, negID, buyer, seller uint64) error {
	if err := cancelOrder(ctx, tx, orderID, itemID, negID); err != nil {
		return err
	}
	if err := notify(ctx, tx, buyer, string(domain.NotifyCancelled), orderID); err != nil {
		return err
	}
	return notify(ctx, tx, seller, string(domain.NotifyCancelled), orderID)
}

// RequestCancel は、取引の取り消しを申請する。
// 購入者の申請で、未発送のまま発送の期限を過ぎていれば、相手の回答を待たずに成立させる（双方に知らせる）。
// すでに申請が出ていても、この「すぐ成立する」場合だけは受け付ける（期限の前に出した申請に答えがないまま期限を過ぎたとき）。
func (r *TradeRepository) RequestCancel(ctx context.Context, orderID uint64, by domain.Side, code domain.CancelReasonCode, reason string, now time.Time) (bool, error) {
	immediate := false
	err := inTx(ctx, r.db, func(tx *sql.Tx) error {
		var status string
		var reqBy sql.NullString
		var shipBy sql.NullTime
		var buyer, seller, itemID, negID uint64
		if err := tx.QueryRowContext(ctx, `SELECT status, cancel_requested_by, ship_deadline, buyer_id, seller_id, item_id, negotiation_id FROM orders WHERE id = ? FOR UPDATE`, orderID).
			Scan(&status, &reqBy, &shipBy, &buyer, &seller, &itemID, &negID); err != nil {
			return fmt.Errorf("lock order: %w", err)
		}
		var deadline *time.Time
		if shipBy.Valid {
			deadline = &shipBy.Time
		}
		immediateNow := domain.CancelIsImmediate(by, domain.OrderStatus(status), deadline, now)
		// 申請できるのは、受け取りの前（発送のあとでもよい）で、申請中でないとき（すぐ成立する場合を除く）
		if (status != string(domain.OrderAwaitingShipment) && status != string(domain.OrderShipped)) || (reqBy.Valid && !immediateNow) {
			return domain.ErrConflict
		}
		if _, err := tx.ExecContext(ctx, `UPDATE orders SET cancel_requested_by = ?, cancel_reason_code = ?, cancel_reason = ?, cancel_requested_at = UTC_TIMESTAMP(3) WHERE id = ?`,
			string(by), string(code), nullString(reason), orderID); err != nil {
			return fmt.Errorf("request cancel: %w", err)
		}
		if immediateNow {
			immediate = true
			return settleCancel(ctx, tx, orderID, itemID, negID, buyer, seller)
		}
		other := seller
		if by == domain.SideSeller {
			other = buyer
		}
		return notify(ctx, tx, other, string(domain.NotifyCancelAsked), orderID)
	})
	return immediate, err
}

// RespondCancel は、相手の申請に答える。同意なら取引を取り消し、商品と探しものをまた相手を探す状態に戻す。
func (r *TradeRepository) RespondCancel(ctx context.Context, orderID uint64, by domain.Side, approve bool) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		var status string
		var reqBy sql.NullString
		var buyer, seller, itemID, negID uint64
		if err := tx.QueryRowContext(ctx, `SELECT status, cancel_requested_by, buyer_id, seller_id, item_id, negotiation_id FROM orders WHERE id = ? FOR UPDATE`, orderID).
			Scan(&status, &reqBy, &buyer, &seller, &itemID, &negID); err != nil {
			return fmt.Errorf("lock order: %w", err)
		}
		// 答えられるのは、申請していない側だけ
		if !reqBy.Valid || reqBy.String == string(by) || (status != "awaiting_shipment" && status != "shipped") {
			return domain.ErrConflict
		}
		requester := buyer
		if reqBy.String == string(domain.SideSeller) {
			requester = seller
		}
		if !approve {
			if _, err := tx.ExecContext(ctx, `UPDATE orders SET cancel_requested_by = NULL, cancel_reason = NULL, cancel_reason_code = NULL, cancel_requested_at = NULL WHERE id = ?`, orderID); err != nil {
				return err
			}
			return notify(ctx, tx, requester, string(domain.NotifyCancelDenied), orderID)
		}
		// 取り消しが成立したら、支払いを返金済みにする（決済はモック）
		if err := cancelOrder(ctx, tx, orderID, itemID, negID); err != nil {
			return err
		}
		return notify(ctx, tx, requester, string(domain.NotifyCancelled), orderID)
	})
}

// UnansweredCancels は、答えを待たずに成立させてよい取り消しの申請が出ている取引（domain.CancelSettlesWithoutAnswer と同じ条件）。
func (r *TradeRepository) UnansweredCancels(ctx context.Context, now time.Time, limit int) ([]uint64, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id FROM orders
		WHERE status IN ('awaiting_shipment','shipped') AND cancel_requested_by IS NOT NULL
		  AND (cancel_requested_at <= ? OR (cancel_requested_by = 'buyer' AND status = 'awaiting_shipment' AND ship_deadline < ?))
		ORDER BY cancel_requested_at, id LIMIT ?`, now.Add(-domain.CancelAnswerWithin).UTC(), now.UTC(), limit)
	if err != nil {
		return nil, fmt.Errorf("unanswered cancels: %w", err)
	}
	defer rows.Close()
	var out []uint64
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// SettleUnansweredCancel は、答えのないまま期限を過ぎた取り消しの申請を、申請どおりに成立させる。
func (r *TradeRepository) SettleUnansweredCancel(ctx context.Context, orderID uint64, now time.Time) (bool, error) {
	ok := false
	err := inTx(ctx, r.db, func(tx *sql.Tx) error {
		var status string
		var reqBy sql.NullString
		var shipBy, reqAt sql.NullTime
		var buyer, seller, itemID, negID uint64
		err := tx.QueryRowContext(ctx, `SELECT status, cancel_requested_by, ship_deadline, cancel_requested_at, buyer_id, seller_id, item_id, negotiation_id FROM orders WHERE id = ? FOR UPDATE`, orderID).
			Scan(&status, &reqBy, &shipBy, &reqAt, &buyer, &seller, &itemID, &negID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("lock order: %w", err)
		}
		if !reqBy.Valid {
			return nil // そのあいだに相手が答えた
		}
		var deadline, requestedAt *time.Time
		if shipBy.Valid {
			deadline = &shipBy.Time
		}
		if reqAt.Valid {
			requestedAt = &reqAt.Time
		}
		if !domain.CancelSettlesWithoutAnswer(domain.Side(reqBy.String), domain.OrderStatus(status), deadline, requestedAt, now) {
			return nil
		}
		ok = true
		return settleCancel(ctx, tx, orderID, itemID, negID, buyer, seller)
	})
	return ok, err
}

// Rate は、当事者が取引の相手を評価する（受け取り済みで、受け付け中の取引に、1人1回だけ）。
func (r *TradeRepository) Rate(ctx context.Context, orderID, raterID uint64, rating domain.Rating, now time.Time) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		var buyer, seller uint64
		var status string
		var delivered sql.NullTime
		err := tx.QueryRowContext(ctx, `SELECT buyer_id, seller_id, status, delivered_at FROM orders WHERE id = ? FOR UPDATE`, orderID).Scan(&buyer, &seller, &status, &delivered)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && raterID != buyer && raterID != seller) {
			return domain.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock order: %w", err)
		}
		if status != string(domain.OrderDelivered) {
			return domain.ErrNotDelivered
		}
		var deliveredAt *time.Time
		if delivered.Valid {
			deliveredAt = &delivered.Time
		}
		if !domain.RatingOpen(deliveredAt, now) {
			return domain.ErrRatingClosed
		}
		ratee := seller
		if raterID == seller {
			ratee = buyer
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO ratings (order_id, rater_id, ratee_id, stars, comment) VALUES (?, ?, ?, ?, ?)`,
			orderID, raterID, ratee, rating.Stars, nullString(rating.Comment))
		if isDuplicate(err) {
			return domain.ErrAlreadyRated
		}
		if err != nil {
			return fmt.Errorf("insert rating: %w", err)
		}
		return nil
	})
}

// RatingBy は、raterID の人がこの取引で相手に付けた評価（まだなら nil）。
func (r *TradeRepository) RatingBy(ctx context.Context, orderID, raterID uint64) (*domain.Rating, error) {
	var rating domain.Rating
	var comment sql.NullString
	err := r.db.QueryRowContext(ctx, `SELECT stars, comment FROM ratings WHERE order_id = ? AND rater_id = ?`, orderID, raterID).Scan(&rating.Stars, &comment)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("rating: %w", err)
	}
	rating.Comment = comment.String
	return &rating, nil
}
