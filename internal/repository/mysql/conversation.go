package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// ConversationRepository は domain.ConversationRepository の MySQL 実装。
type ConversationRepository struct {
	db *sql.DB
}

// NewConversationRepository を作る。
func NewConversationRepository(db *sql.DB) *ConversationRepository {
	return &ConversationRepository{db: db}
}

const convSelect = `SELECT c.id, c.negotiation_id, n.status, c.order_id, c.buyer_id, c.seller_id, i.id, i.name,
	COALESCE((SELECT object_name FROM item_images im WHERE im.item_id = i.id ORDER BY sort_order LIMIT 1), ''),
	lm.id, lm.sender_id, lm.body, lm.created_at,
	n.agreed_price, o.price, COALESCE(o.status, ''), o.cancel_requested_by, o.ship_deadline
	FROM conversations c
	JOIN negotiations n ON n.id = c.negotiation_id
	JOIN items i ON i.id = n.item_id
	LEFT JOIN orders o ON o.id = c.order_id
	LEFT JOIN messages lm ON lm.id = (SELECT MAX(id) FROM messages WHERE conversation_id = c.id)`

// activeConversation は、「いま有効なやりとり」の条件（出品・探しものの詳細に出す conversation_id）。
// 金額がまとまったあとの会話のうち、確認待ち（agreed）・交渉し直し中（running）のものと、成立した取引（取り消されたものは除く）のもの。
// まとまらずに終わった会話（読むだけ）と、取り消された取引の会話は入れない（出品・探しものは、また別の相手を探している）。
// c は conversations、n は negotiations、o は c.order_id で LEFT JOIN した orders。
const activeConversation = `(n.status IN ('agreed','running') OR (n.status = 'completed' AND o.status IN ('awaiting_shipment','shipped','delivered')))`

func scanConversation(row interface{ Scan(...any) error }) (domain.Conversation, error) {
	var c domain.Conversation
	var mid, sender, order sql.NullInt64
	var body sql.NullString
	var at sql.NullTime
	var status, orderStatus string
	var agreed, price sql.NullInt64
	var cancelBy sql.NullString
	var shipBy sql.NullTime
	err := row.Scan(&c.ID, &c.NegotiationID, &status, &order, &c.BuyerID, &c.SellerID, &c.ItemID, &c.ItemName, &c.ItemImage, &mid, &sender, &body, &at,
		&agreed, &price, &orderStatus, &cancelBy, &shipBy)
	c.NegotiationStatus, c.OrderID, c.OrderStatus = domain.NegotiationStatus(status), uint64(order.Int64), domain.OrderStatus(orderStatus)
	// まとまった金額: 取引が成立していればその金額、確認待ちなら合意した金額
	switch {
	case price.Valid:
		p := uint32(price.Int64)
		c.Price = &p
	case c.NegotiationStatus == domain.NegAgreed && agreed.Valid:
		p := uint32(agreed.Int64)
		c.Price = &p
	}
	if cancelBy.Valid {
		side := domain.Side(cancelBy.String)
		c.CancelRequestedBy = &side
	}
	if shipBy.Valid {
		c.ShipDeadline = &shipBy.Time
	}
	if mid.Valid {
		c.Last = &domain.Message{ID: uint64(mid.Int64), ConversationID: c.ID, SenderID: uint64(sender.Int64), Body: body.String, CreatedAt: at.Time}
	}
	return c, err
}

// Find は会話を返す。
func (r *ConversationRepository) Find(ctx context.Context, id uint64) (domain.Conversation, error) {
	c, err := scanConversation(r.db.QueryRowContext(ctx, convSelect+` WHERE c.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return c, domain.ErrNotFound
	}
	if err != nil {
		return c, fmt.Errorf("find conversation: %w", err)
	}
	return c, nil
}

// ListByUser は、その人の会話を新しい順に返す。
func (r *ConversationRepository) ListByUser(ctx context.Context, userID uint64) ([]domain.Conversation, error) {
	rows, err := r.db.QueryContext(ctx, convSelect+` WHERE c.buyer_id = ? OR c.seller_id = ? ORDER BY COALESCE(lm.created_at, c.created_at) DESC, c.id DESC`, userID, userID)
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	defer rows.Close()
	var out []domain.Conversation
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Messages は、afterID より新しいメッセージを古い順に返す。
func (r *ConversationRepository) Messages(ctx context.Context, convID, afterID uint64, limit int) ([]domain.Message, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, conversation_id, sender_id, body, created_at FROM messages
		WHERE conversation_id = ? AND id > ? ORDER BY id LIMIT ?`, convID, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	defer rows.Close()
	var out []domain.Message
	for rows.Next() {
		var m domain.Message
		if err := rows.Scan(&m.ID, &m.ConversationID, &m.SenderID, &m.Body, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// RecentMessages は、新しいほうから最大 limit 件のメッセージを、古い順に返す。
func (r *ConversationRepository) RecentMessages(ctx context.Context, convID uint64, limit int) ([]domain.Message, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, conversation_id, sender_id, body, created_at FROM messages
		WHERE conversation_id = ? ORDER BY id DESC LIMIT ?`, convID, limit)
	if err != nil {
		return nil, fmt.Errorf("recent messages: %w", err)
	}
	defer rows.Close()
	var out []domain.Message
	for rows.Next() {
		var m domain.Message
		if err := rows.Scan(&m.ID, &m.ConversationID, &m.SenderID, &m.Body, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// Send はメッセージを保存し、相手のお知らせに出す。
// 同じ会話で読んでいないお知らせがあれば、新しく作らずに時刻だけ新しくする（お知らせが最初の1通で止まらないように）。
// メールは、前に送ってから domain.MessageMailInterval が過ぎていれば、もう一度送る。
func (r *ConversationRepository) Send(ctx context.Context, m domain.Message) (domain.Message, error) {
	err := inTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO messages (conversation_id, sender_id, body) VALUES (?, ?, ?)`, m.ConversationID, m.SenderID, m.Body)
		if err != nil {
			return fmt.Errorf("send message: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT id, created_at FROM messages WHERE id = ?`, id).Scan(&m.ID, &m.CreatedAt); err != nil {
			return err
		}
		var buyer, seller uint64
		if err := tx.QueryRowContext(ctx, `SELECT buyer_id, seller_id FROM conversations WHERE id = ?`, m.ConversationID).Scan(&buyer, &seller); err != nil {
			return err
		}
		to := buyer
		if m.SenderID == buyer {
			to = seller
		}
		var noteID uint64
		var emailed sql.NullTime
		err = tx.QueryRowContext(ctx, `SELECT id, emailed_at FROM notifications WHERE user_id = ? AND type = 'message' AND ref_id = ? AND read_at IS NULL
			ORDER BY id DESC LIMIT 1 FOR UPDATE`, to, m.ConversationID).Scan(&noteID, &emailed)
		if errors.Is(err, sql.ErrNoRows) {
			return notify(ctx, tx, to, string(domain.NotifyMessage), m.ConversationID)
		}
		if err != nil {
			return fmt.Errorf("unread message notification: %w", err)
		}
		var emailedAt *time.Time
		if emailed.Valid {
			emailedAt = &emailed.Time
		}
		if !domain.ShouldMailMessageAgain(emailedAt, m.CreatedAt) {
			_, err := tx.ExecContext(ctx, `UPDATE notifications SET created_at = UTC_TIMESTAMP(3) WHERE id = ?`, noteID)
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE notifications SET created_at = UTC_TIMESTAMP(3), emailed_at = NULL WHERE id = ?`, noteID); err != nil {
			return err
		}
		return enqueueJob(ctx, tx, string(domain.JobSendEmail), noteID)
	})
	return m, err
}

// MarkRead は、その会話の新着メッセージのお知らせを既読にする（メッセージを読み込んだとき）。
func (r *ConversationRepository) MarkRead(ctx context.Context, convID, userID uint64) error {
	if _, err := r.db.ExecContext(ctx, `UPDATE notifications SET read_at = UTC_TIMESTAMP(3)
		WHERE user_id = ? AND type = 'message' AND ref_id = ? AND read_at IS NULL`, userID, convID); err != nil {
		return fmt.Errorf("mark messages read: %w", err)
	}
	return nil
}
