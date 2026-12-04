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

// AgentRepository は domain.AgentRepository の MySQL 実装。
type AgentRepository struct {
	db *sql.DB
}

// NewAgentRepository を作る。
func NewAgentRepository(db *sql.DB) *AgentRepository { return &AgentRepository{db: db} }

// dealSelect は、交渉と、そこから成立した取引（あれば最新の1件）・会話・商品・探しものをまとめて読む。
const dealSelect = `SELECT n.id, COALESCE(o.id, 0), COALESCE(c.id, 0), n.item_id, m.purchase_intent_id, n.buyer_id, n.seller_id, i.name,
	COALESCE((SELECT object_name FROM item_images im WHERE im.item_id = i.id ORDER BY sort_order LIMIT 1), ''),
	pi.required_attributes, pi.original_text, n.status, n.round, n.max_rounds, n.agreed_price, n.expires_at,
	COALESCE(o.status, ''), COALESCE(o.price, 0), o.cancel_requested_by, o.ship_deadline, o.auto_complete_at, o.delivered_at
	FROM negotiations n
	JOIN matches m ON m.id = n.match_id
	JOIN items i ON i.id = n.item_id
	JOIN purchase_intents pi ON pi.id = m.purchase_intent_id
	LEFT JOIN conversations c ON c.negotiation_id = n.id
	LEFT JOIN orders o ON o.id = (SELECT MAX(id) FROM orders WHERE negotiation_id = n.id)`

func scanDeal(row interface{ Scan(...any) error }) (domain.Deal, error) {
	var d domain.Deal
	var req []byte
	var status, orderStatus string
	var agreed sql.NullInt64
	var expires, shipBy, autoAt, delivered sql.NullTime
	var cancelBy sql.NullString
	if err := row.Scan(&d.NegotiationID, &d.OrderID, &d.ConversationID, &d.ItemID, &d.IntentID, &d.BuyerID, &d.SellerID, &d.ItemName, &d.ItemImage,
		&req, &d.IntentText, &status, &d.Round, &d.MaxRounds, &agreed, &expires, &orderStatus, &d.OrderPrice, &cancelBy, &shipBy, &autoAt, &delivered); err != nil {
		return d, err
	}
	var cond conditionsJSON
	_ = json.Unmarshal(req, &cond) // まとめが読めなければ、文章の先頭を名前に使う
	d.IntentSummary = cond.Summary
	d.Status, d.OrderStatus = domain.NegotiationStatus(status), domain.OrderStatus(orderStatus)
	if agreed.Valid {
		p := uint32(agreed.Int64)
		d.AgreedPrice = &p
	}
	if expires.Valid {
		t := expires.Time
		d.ExpiresAt = &t
	}
	if cancelBy.Valid {
		s := domain.Side(cancelBy.String)
		d.CancelRequestedBy = &s
	}
	if shipBy.Valid {
		t := shipBy.Time
		d.ShipDeadline = &t
	}
	if autoAt.Valid {
		t := autoAt.Time
		d.AutoCompleteAt = &t
	}
	if delivered.Valid {
		t := delivered.Time
		d.DeliveredAt = &t
	}
	return d, nil
}

// ActiveDeals は、進行中の交渉と、終わっていない取引。
func (r *AgentRepository) ActiveDeals(ctx context.Context, userID uint64) ([]domain.Deal, error) {
	rows, err := r.db.QueryContext(ctx, dealSelect+`
		WHERE (n.buyer_id = ? OR n.seller_id = ?)
		  AND (n.status IN ('running','agreed') OR o.status IN ('awaiting_shipment','shipped'))
		ORDER BY n.last_activity_at DESC, n.id DESC`, userID, userID)
	if err != nil {
		return nil, fmt.Errorf("active deals: %w", err)
	}
	defer rows.Close()
	var out []domain.Deal
	for rows.Next() {
		d, err := scanDeal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// UnratedDeals は、終わった取引のうち、まだ自分が評価していないもの（受け取りが since 以降）。
func (r *AgentRepository) UnratedDeals(ctx context.Context, userID uint64, since time.Time) ([]domain.Deal, error) {
	rows, err := r.db.QueryContext(ctx, dealSelect+`
		WHERE (n.buyer_id = ? OR n.seller_id = ?) AND o.status = 'delivered' AND o.delivered_at >= ?
		  AND NOT EXISTS (SELECT 1 FROM ratings rt WHERE rt.order_id = o.id AND rt.rater_id = ?)
		ORDER BY o.delivered_at DESC, o.id DESC`, userID, userID, since.UTC(), userID)
	if err != nil {
		return nil, fmt.Errorf("unrated deals: %w", err)
	}
	defer rows.Close()
	var out []domain.Deal
	for rows.Next() {
		d, err := scanDeal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// UnreadNotices は、未読のお知らせと、それぞれが指す交渉・取引。指す先が見つからないお知らせは飛ばす。
func (r *AgentRepository) UnreadNotices(ctx context.Context, userID uint64, types []domain.NotificationType, limit int) ([]domain.NoticeWithDeal, error) {
	if len(types) == 0 || limit <= 0 {
		return nil, nil
	}
	args := []any{userID}
	for _, t := range types {
		args = append(args, string(t))
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+notificationColumns+` FROM notifications
		WHERE user_id = ? AND read_at IS NULL AND type IN (?`+strings.Repeat(",?", len(types)-1)+`)
		ORDER BY created_at DESC, id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, fmt.Errorf("unread notices: %w", err)
	}
	var notes []domain.Notification
	for rows.Next() {
		n, err := scanNotification(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		notes = append(notes, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]domain.NoticeWithDeal, 0, len(notes))
	for _, n := range notes {
		kind, ok := domain.NoticeRef(n.Type)
		if !ok {
			continue
		}
		where := ` WHERE n.id = ?`
		switch kind {
		case domain.NoticeRefOrder:
			where = ` WHERE n.id = (SELECT negotiation_id FROM orders WHERE id = ?)`
		case domain.NoticeRefConversation:
			where = ` WHERE n.id = (SELECT negotiation_id FROM conversations WHERE id = ?)`
		}
		d, err := scanDeal(r.db.QueryRowContext(ctx, dealSelect+where, n.RefID))
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("notice deal: %w", err)
		}
		out = append(out, domain.NoticeWithDeal{Notification: n, Deal: d})
	}
	return out, nil
}
