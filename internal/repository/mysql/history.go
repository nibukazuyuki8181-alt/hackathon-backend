package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// HistoryRepository は domain.HistoryRepository の MySQL 実装（デモ用アカウントの取引の履歴の見本）。
type HistoryRepository struct {
	db *sql.DB
}

// NewHistoryRepository を作る。
func NewHistoryRepository(db *sql.DB) *HistoryRepository { return &HistoryRepository{db: db} }

// historyAutoComplete は、発送から自動で受け取り済みにするまでの日数（本番の設定と同じ9日）。
const historyAutoComplete = 9 * 24 * time.Hour

// historyShipWithin は、購入から発送の期限までの日数（本番の設定と同じ7日）。
const historyShipWithin = 7 * 24 * time.Hour

// EnsurePartner は、相手のアカウントを探し、なければ作る。
func (r *HistoryRepository) EnsurePartner(ctx context.Context, p domain.HistoryPartner) (uint64, error) {
	if _, err := r.db.ExecContext(ctx, `INSERT INTO users (firebase_uid, email, display_name, bio, role, is_demo, email_notify, created_at)
		VALUES (?, ?, ?, ?, 'user', TRUE, FALSE, ?)
		ON DUPLICATE KEY UPDATE display_name = VALUES(display_name), bio = VALUES(bio)`,
		"seed:"+p.Email, p.Email, p.DisplayName, p.Bio, p.CreatedAt.UTC()); err != nil {
		return 0, fmt.Errorf("history partner %s: %w", p.Email, err)
	}
	var id uint64
	if err := r.db.QueryRowContext(ctx, `SELECT id FROM users WHERE email = ?`, p.Email).Scan(&id); err != nil {
		return 0, fmt.Errorf("history partner %s: %w", p.Email, err)
	}
	return id, nil
}

// HasTradesWith は、userID がこの相手たちと取引したことがあるか。
func (r *HistoryRepository) HasTradesWith(ctx context.Context, userID uint64, partnerIDs []uint64) (bool, error) {
	if len(partnerIDs) == 0 {
		return false, nil
	}
	args := []any{userID, userID}
	for _, id := range partnerIDs {
		args = append(args, id, id)
	}
	conds := make([]string, len(partnerIDs))
	for i := range partnerIDs {
		conds[i] = "(buyer_id = ? OR seller_id = ?)"
	}
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders WHERE (buyer_id = ? OR seller_id = ?) AND (`+strings.Join(conds, " OR ")+`)`, args...).Scan(&n)
	return n > 0, err
}

// SetCreatedAtNoLaterThan は、会員の登録日を since より後なら since にする。
func (r *HistoryRepository) SetCreatedAtNoLaterThan(ctx context.Context, userID uint64, since time.Time) error {
	_, err := r.db.ExecContext(ctx, `UPDATE users SET created_at = ? WHERE id = ? AND created_at > ?`, since.UTC(), userID, since.UTC())
	return err
}

// RenameUser は、表示名を変える。会員がいなければ何もしない。
func (r *HistoryRepository) RenameUser(ctx context.Context, email, displayName string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE users SET display_name = ? WHERE email = ?`, displayName, email)
	return err
}

// Insert は、取引をまとめて1つのトランザクションで入れる。途中で失敗したら何も残らない。
func (r *HistoryRepository) Insert(ctx context.Context, trades []domain.HistoryTrade) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		for _, t := range trades {
			if err := insertHistoryTrade(ctx, tx, t); err != nil {
				return fmt.Errorf("history %q: %w", t.ItemName, err)
			}
		}
		return nil
	})
}

// InsertListings は、出品中の商品を入れる（相手探しの job は積まない）。同じ名前の出品中の商品があれば飛ばす。
func (r *HistoryRepository) InsertListings(ctx context.Context, listings []domain.HistoryListing) (int, error) {
	n := 0
	err := inTx(ctx, r.db, func(tx *sql.Tx) error {
		n = 0
		for _, l := range listings {
			var exists bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM items WHERE owner_id = ? AND name = ? AND status = 'active')`, l.OwnerID, l.ItemName).Scan(&exists); err != nil {
				return err
			}
			if exists {
				continue
			}
			at := l.ListedAt.UTC()
			res, err := tx.ExecContext(ctx, "INSERT INTO items (owner_id, category_id, name, `condition`, description, min_price, negotiation_style, shipping_method, shipping_payer, status, accept_offers, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'seller', 'active', TRUE, ?, ?)",
				l.OwnerID, l.CategoryID, l.ItemName, string(l.Condition), nullString(l.Description), l.MinPrice, string(l.NegotiationStyle), string(l.ShippingMethod), at, at)
			if err != nil {
				return fmt.Errorf("listing %q: %w", l.ItemName, err)
			}
			itemID, _ := res.LastInsertId()
			if l.ImageObject != "" {
				if _, err := tx.ExecContext(ctx, `INSERT INTO item_images (item_id, owner_id, object_name, kind, sort_order, created_at) VALUES (?, ?, ?, 'main', 0, ?)`,
					itemID, l.OwnerID, l.ImageObject, at); err != nil {
					return fmt.Errorf("listing image: %w", err)
				}
			}
			for k, v := range l.Attributes {
				if _, err := tx.ExecContext(ctx, "INSERT INTO item_attributes (item_id, `key`, value, verification_status, source, updated_at) VALUES (?, ?, ?, 'user_confirmed', 'user', ?)",
					itemID, k, v, at); err != nil {
					return fmt.Errorf("listing attribute: %w", err)
				}
			}
			n++
		}
		return nil
	})
	return n, err
}

func insertHistoryTrade(ctx context.Context, tx *sql.Tx, t domain.HistoryTrade) error {
	if t.Status != domain.OrderDelivered && t.Status != domain.OrderShipped && t.Status != domain.OrderAwaitingShipment {
		return fmt.Errorf("unsupported status %q", t.Status)
	}
	if (t.Status != domain.OrderAwaitingShipment) != (t.ShippedAt != nil) || (t.Status == domain.OrderDelivered) != (t.ReceivedAt != nil) {
		return errors.New("shipped/received times do not match the status")
	}
	utc := func(x time.Time) time.Time { return x.UTC() }

	// 出品（売れたもの）
	res, err := tx.ExecContext(ctx, "INSERT INTO items (owner_id, category_id, name, `condition`, description, min_price, negotiation_style, shipping_method, shipping_payer, status, accept_offers, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, 'balanced', ?, 'seller', 'sold', FALSE, ?, ?)",
		t.SellerID, t.CategoryID, t.ItemName, string(t.Condition), nullString(t.Description), t.MinPrice, string(t.ShippingMethod), utc(t.ListedAt), utc(t.OrderedAt))
	if err != nil {
		return fmt.Errorf("item: %w", err)
	}
	itemID, _ := res.LastInsertId()
	if t.ImageObject != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO item_images (item_id, owner_id, object_name, kind, sort_order, created_at) VALUES (?, ?, ?, 'main', 0, ?)`,
			itemID, t.SellerID, t.ImageObject, utc(t.ListedAt)); err != nil {
			return fmt.Errorf("image: %w", err)
		}
	}
	for k, v := range t.Attributes {
		if _, err := tx.ExecContext(ctx, "INSERT INTO item_attributes (item_id, `key`, value, verification_status, source, updated_at) VALUES (?, ?, ?, 'user_confirmed', 'user', ?)",
			itemID, k, v, utc(t.ListedAt)); err != nil {
			return fmt.Errorf("attribute: %w", err)
		}
	}

	// 購入者の探しもの（見つかったもの）
	req, _ := json.Marshal(conditionsJSON{Criteria: []domain.Criterion{}, Summary: t.WantSummary})
	res, err = tx.ExecContext(ctx, `INSERT INTO purchase_intents (user_id, original_text, category_id, required_attributes, preferred_attributes, desired_condition, max_price, negotiation_style, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, '[]', 'fair', ?, 'balanced', 'fulfilled', ?, ?)`,
		t.BuyerID, t.WantText, t.CategoryID, req, t.WantMax, utc(t.WantedAt), utc(t.OrderedAt))
	if err != nil {
		return fmt.Errorf("intent: %w", err)
	}
	intentID, _ := res.LastInsertId()

	// マッチングと交渉
	start := t.ListedAt
	if t.WantedAt.After(start) {
		start = t.WantedAt
	}
	matchedAt := start.Add(10 * time.Minute)
	res, err = tx.ExecContext(ctx, `INSERT INTO matches (item_id, purchase_intent_id, status, score, unconfirmed_keys, reason, created_at) VALUES (?, ?, 'match', 88, '[]', ?, ?)`,
		itemID, intentID, "探しものの条件に合っています", utc(matchedAt))
	if err != nil {
		return fmt.Errorf("match: %w", err)
	}
	matchID, _ := res.LastInsertId()
	last := matchedAt
	if n := len(t.Moves); n > 0 {
		last = t.Moves[n-1].At
	}
	res, err = tx.ExecContext(ctx, `INSERT INTO negotiations (match_id, item_id, buyer_id, seller_id, status, round, max_rounds, next_turn, agreed_price, agreement_reason,
		buyer_approved_at, seller_approved_at, last_activity_at, created_at) VALUES (?, ?, ?, ?, 'completed', ?, 4, NULL, ?, ?, ?, ?, ?, ?)`,
		matchID, itemID, t.BuyerID, t.SellerID, (len(t.Moves)+1)/2, t.Price, "双方の希望の範囲で合意しました", utc(t.OrderedAt), utc(last), utc(t.OrderedAt), utc(matchedAt))
	if err != nil {
		return fmt.Errorf("negotiation: %w", err)
	}
	negID, _ := res.LastInsertId()
	for _, m := range t.Moves {
		role := "buyer_agent"
		if m.Side == domain.SideSeller {
			role = "seller_agent"
		}
		var price any
		if m.Price > 0 {
			price = m.Price
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO negotiation_messages (negotiation_id, role, action, price, message, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			negID, role, string(m.Action), price, m.Message, utc(m.At)); err != nil {
			return fmt.Errorf("move: %w", err)
		}
	}

	// 取引
	fee, profit := domain.SalesFee(t.Price)
	shipTo, _ := json.Marshal(t.ShipTo)
	payout := "held"
	if t.Status == domain.OrderDelivered {
		payout = "released"
	}
	var shipped, received, autoAt any
	if t.ShippedAt != nil {
		shipped = utc(*t.ShippedAt)
		autoAt = utc(t.ShippedAt.Add(historyAutoComplete))
	}
	if t.ReceivedAt != nil {
		received = utc(*t.ReceivedAt)
	}
	res, err = tx.ExecContext(ctx, `INSERT INTO orders (item_id, buyer_id, seller_id, price, fee, profit, shipping_method, shipping_payer, payment_method, payment_label,
		payment_status, paid_at, payout_status, ship_deadline, auto_complete_at, ship_to, negotiation_id, status, created_at, shipped_at, delivered_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'seller', 'card', 'VISA ・・・・4242', 'paid', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		itemID, t.BuyerID, t.SellerID, t.Price, fee, profit, string(t.ShippingMethod), utc(t.OrderedAt), payout, utc(t.OrderedAt.Add(historyShipWithin)), autoAt,
		shipTo, negID, string(t.Status), utc(t.OrderedAt), shipped, received)
	if err != nil {
		return fmt.Errorf("order: %w", err)
	}
	orderID, _ := res.LastInsertId()
	if t.Status == domain.OrderShipped {
		// 本番の発送と同じく、自動で受け取り済みにする job を積む
		if _, err := tx.ExecContext(ctx, `INSERT INTO jobs (type, ref_id, run_after) VALUES (?, ?, ?)`,
			string(domain.JobAutoCompleteOrder), orderID, autoAt); err != nil {
			return fmt.Errorf("auto complete job: %w", err)
		}
	}

	// 会話とメッセージ
	res, err = tx.ExecContext(ctx, `INSERT INTO conversations (negotiation_id, order_id, buyer_id, seller_id, created_at) VALUES (?, ?, ?, ?, ?)`,
		negID, orderID, t.BuyerID, t.SellerID, utc(t.OrderedAt))
	if err != nil {
		return fmt.Errorf("conversation: %w", err)
	}
	convID, _ := res.LastInsertId()
	for _, m := range t.Messages {
		if _, err := tx.ExecContext(ctx, `INSERT INTO messages (conversation_id, sender_id, body, created_at) VALUES (?, ?, ?, ?)`,
			convID, m.SenderID, m.Body, utc(m.At)); err != nil {
			return fmt.Errorf("message: %w", err)
		}
	}

	// 評価
	for _, rt := range t.Ratings {
		if _, err := tx.ExecContext(ctx, `INSERT INTO ratings (order_id, rater_id, ratee_id, stars, comment, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			orderID, rt.RaterID, rt.RateeID, rt.Stars, nullString(rt.Comment), utc(rt.At)); err != nil {
			return fmt.Errorf("rating: %w", err)
		}
	}

	// お知らせ（メールは送らない。送った扱いにしておく）
	for _, n := range t.Notices {
		ref := orderID
		if n.OnConversation {
			ref = convID
		}
		var readAt any
		if n.Read {
			readAt = utc(n.At)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO notifications (user_id, type, ref_id, read_at, emailed_at, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			n.UserID, string(n.Type), ref, readAt, utc(n.At), utc(n.At)); err != nil {
			return fmt.Errorf("notice: %w", err)
		}
	}
	return nil
}
