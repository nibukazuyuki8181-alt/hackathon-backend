package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// NegotiationRepository は domain.NegotiationRepository の MySQL 実装。
type NegotiationRepository struct {
	db *sql.DB
}

// NewNegotiationRepository を作る。
func NewNegotiationRepository(db *sql.DB) *NegotiationRepository {
	return &NegotiationRepository{db: db}
}

const negColumns = `n.id, n.match_id, n.item_id, m.purchase_intent_id, n.buyer_id, n.seller_id, n.status, n.round, n.max_rounds, n.next_turn,
	n.agreed_price, n.last_activity_at, n.expires_at, n.created_at`

func scanNegotiation(row interface{ Scan(...any) error }) (domain.Negotiation, error) {
	var n domain.Negotiation
	var status string
	var next sql.NullString
	var agreed sql.NullInt64
	var expires sql.NullTime
	err := row.Scan(&n.ID, &n.MatchID, &n.ItemID, &n.IntentID, &n.BuyerID, &n.SellerID, &status, &n.Round, &n.MaxRounds, &next,
		&agreed, &n.LastActivityAt, &expires, &n.CreatedAt)
	n.Status, n.NextTurn = domain.NegotiationStatus(status), domain.Side(next.String)
	if agreed.Valid {
		v := uint32(agreed.Int64)
		n.AgreedPrice = &v
	}
	if expires.Valid {
		n.ExpiresAt = &expires.Time
	}
	return n, err
}

var roleOf = map[domain.Side]string{domain.SideBuyer: "buyer_agent", domain.SideSeller: "seller_agent"}

// Find は交渉と記録（交渉係の発言だけ）を返す。
func (r *NegotiationRepository) Find(ctx context.Context, id uint64) (domain.Negotiation, error) {
	n, err := scanNegotiation(r.db.QueryRowContext(ctx, `SELECT `+negColumns+` FROM negotiations n JOIN matches m ON m.id = n.match_id WHERE n.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return n, domain.ErrNotFound
	}
	if err != nil {
		return n, fmt.Errorf("find negotiation: %w", err)
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id, role, action, price, message, reason, prompt_version, created_at
		FROM negotiation_messages WHERE negotiation_id = ? AND role IN ('buyer_agent','seller_agent') ORDER BY id`, id)
	if err != nil {
		return n, fmt.Errorf("find messages: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var m domain.NegotiationMessage
		var role, action string
		var price sql.NullInt64
		var msg, reason, pv sql.NullString
		if err := rows.Scan(&m.ID, &role, &action, &price, &msg, &reason, &pv, &m.CreatedAt); err != nil {
			return n, err
		}
		m.Side = domain.SideBuyer
		if role == "seller_agent" {
			m.Side = domain.SideSeller
		}
		m.Move = domain.Move{Action: domain.MoveAction(action), Price: uint32(price.Int64), Message: msg.String, Reason: reason.String}
		m.PromptVersion = pv.String
		n.Messages = append(n.Messages, m)
	}
	return n, rows.Err()
}

// Record は1手を記録して状態を進める。交渉が running で手番が side のときだけ（二重実行を防ぐ）。
func (r *NegotiationRepository) Record(ctx context.Context, id uint64, side domain.Side, mv domain.Move, promptVersion string, out domain.Outcome, expiresAt *time.Time) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		var status string
		var next sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT status, next_turn FROM negotiations WHERE id = ? FOR UPDATE`, id).Scan(&status, &next); err != nil {
			return fmt.Errorf("lock negotiation: %w", err)
		}
		if status != string(domain.NegRunning) || next.String != string(side) {
			return domain.ErrConflict
		}
		var price any
		if mv.Price > 0 {
			price = mv.Price
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO negotiation_messages (negotiation_id, role, action, price, message, reason, prompt_version)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, id, roleOf[side], string(mv.Action), price, truncateStr(mv.Message, 500), truncateStr(mv.Reason, 500), promptVersion); err != nil {
			return fmt.Errorf("insert message: %w", err)
		}
		var next2 any
		if out.Status == domain.NegRunning {
			next2 = string(out.NextTurn)
		}
		var agreed any
		if out.Agreed != nil {
			agreed = *out.Agreed
		}
		// 出品者は出品のときに「この金額以上なら確認なしで売れる」に同意しているので、まとまった時点で出品者の承認を入れる
		if _, err := tx.ExecContext(ctx, `UPDATE negotiations SET status = ?, round = ?, next_turn = ?, agreed_price = ?,
			agreement_reason = CASE WHEN ? = 'agreed' THEN ? ELSE agreement_reason END,
			seller_approved_at = CASE WHEN ? = 'agreed' THEN UTC_TIMESTAMP(3) ELSE seller_approved_at END,
			last_activity_at = UTC_TIMESTAMP(3), expires_at = ? WHERE id = ?`,
			string(out.Status), out.Round, next2, agreed, string(out.Status), truncateStr(mv.Reason, 500), string(out.Status), expiresAt, id); err != nil {
			return fmt.Errorf("update negotiation: %w", err)
		}
		switch out.Status {
		case domain.NegRunning:
			return enqueueJob(ctx, tx, string(domain.JobNegotiateTurn), id)
		case domain.NegAgreed:
			// 確かめて購入するのは購入者だけなので、購入者にだけ知らせる
			var buyer uint64
			if err := tx.QueryRowContext(ctx, `SELECT buyer_id FROM negotiations WHERE id = ?`, id).Scan(&buyer); err != nil {
				return fmt.Errorf("agreed buyer: %w", err)
			}
			if err := notify(ctx, tx, buyer, string(domain.NotifyAgreed), id); err != nil {
				return err
			}
			// 金額がまとまった時点から、2人でメッセージをやりとりできる
			if err := openConversation(ctx, tx, id); err != nil {
				return err
			}
			if expiresAt != nil {
				return enqueueJobAfter(ctx, tx, string(domain.JobExpireNegotiation), id, time.Until(*expiresAt).Microseconds())
			}
		case domain.NegFailed:
			if err := notifyBoth(ctx, tx, id, string(domain.NotifyFailed)); err != nil {
				return err
			}
			return release(ctx, tx, id)
		}
		return nil
	})
}

// release は、終わった交渉の出品と探しものを募集中に戻し、組み合わせを閉じて、それぞれ別の相手を探し直す job を積む。
func release(ctx context.Context, tx *sql.Tx, negID uint64) error {
	var itemID, intentID uint64
	if err := tx.QueryRowContext(ctx, `SELECT n.item_id, m.purchase_intent_id FROM negotiations n JOIN matches m ON m.id = n.match_id WHERE n.id = ?`, negID).Scan(&itemID, &intentID); err != nil {
		return fmt.Errorf("release: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE matches m JOIN negotiations n ON n.match_id = m.id SET m.status = 'closed' WHERE n.id = ?`, negID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE items SET status = 'active', version = version + 1 WHERE id = ? AND status = 'negotiating'`, itemID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE purchase_intents SET status = 'active' WHERE id = ? AND status = 'negotiating'`, intentID); err != nil {
		return err
	}
	if err := enqueueJob(ctx, tx, string(domain.JobMatchItem), itemID); err != nil {
		return err
	}
	return enqueueJob(ctx, tx, string(domain.JobMatchIntent), intentID)
}

// Fail は、交渉を不成立で終わらせる（running のときだけ）。
func (r *NegotiationRepository) Fail(ctx context.Context, id uint64, reason string) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		var status string
		if err := tx.QueryRowContext(ctx, `SELECT status FROM negotiations WHERE id = ? FOR UPDATE`, id).Scan(&status); err != nil {
			return fmt.Errorf("lock negotiation: %w", err)
		}
		if status != string(domain.NegRunning) {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE negotiations SET status = 'failed', next_turn = NULL, agreement_reason = ?, last_activity_at = UTC_TIMESTAMP(3) WHERE id = ?`,
			truncateStr(reason, 500), id); err != nil {
			return err
		}
		if err := notifyBoth(ctx, tx, id, string(domain.NotifyFailed)); err != nil {
			return err
		}
		return release(ctx, tx, id)
	})
}

// ListByUser は、その人が当事者の交渉を新しい順に返す（記録は含めない）。
func (r *NegotiationRepository) ListByUser(ctx context.Context, userID uint64, limit int) ([]domain.Negotiation, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+negColumns+` FROM negotiations n JOIN matches m ON m.id = n.match_id
		WHERE n.buyer_id = ? OR n.seller_id = ? ORDER BY n.last_activity_at DESC, n.id DESC LIMIT ?`, userID, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("list negotiations: %w", err)
	}
	defer rows.Close()
	var out []domain.Negotiation
	for rows.Next() {
		n, err := scanNegotiation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// Redo は、agreed の交渉を購入者の指示で running に戻す（1回だけ）。
func (r *NegotiationRepository) Redo(ctx context.Context, id uint64, in domain.Instruction) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		var status string
		var used bool
		var seller uint64
		if err := tx.QueryRowContext(ctx, `SELECT status, buyer_redo_used, seller_id FROM negotiations WHERE id = ? FOR UPDATE`, id).Scan(&status, &used, &seller); err != nil {
			return fmt.Errorf("lock negotiation: %w", err)
		}
		if status != string(domain.NegAgreed) || used {
			return domain.ErrConflict
		}
		if _, err := tx.ExecContext(ctx, `UPDATE negotiations SET status = 'running', max_rounds = max_rounds + ?, next_turn = 'buyer',
			agreed_price = NULL, expires_at = NULL, buyer_approved_at = NULL, seller_approved_at = NULL, buyer_redo_used = TRUE,
			last_activity_at = UTC_TIMESTAMP(3) WHERE id = ?`, domain.RedoExtraRounds, id); err != nil {
			return fmt.Errorf("redo: %w", err)
		}
		var price any
		if in.TargetPrice != nil {
			price = *in.TargetPrice
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO negotiation_messages (negotiation_id, role, action, price, message) VALUES (?, 'buyer_user', 'instruct', ?, ?)`,
			id, price, nullString(in.Note)); err != nil {
			return fmt.Errorf("insert instruction: %w", err)
		}
		// 出品者にだけ「交渉し直しになった」と知らせる（指示の中身は知らせない）
		if err := notify(ctx, tx, seller, string(domain.NotifyRedoRequested), id); err != nil {
			return err
		}
		return enqueueJob(ctx, tx, string(domain.JobNegotiateTurn), id)
	})
}

// LatestInstruction は、side の最新の指示（なければ nil）。相手の指示は返さない。
func (r *NegotiationRepository) LatestInstruction(ctx context.Context, id uint64, side domain.Side) (*domain.Instruction, error) {
	role := "buyer_user"
	if side == domain.SideSeller {
		role = "seller_user"
	}
	var price sql.NullInt64
	var note sql.NullString
	err := r.db.QueryRowContext(ctx, `SELECT price, message FROM negotiation_messages WHERE negotiation_id = ? AND role = ? AND action = 'instruct' ORDER BY id DESC LIMIT 1`, id, role).Scan(&price, &note)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	in := &domain.Instruction{Note: note.String}
	if price.Valid {
		p := uint32(price.Int64)
		in.TargetPrice = &p
	}
	return in, nil
}

// RedoUsed は、購入者が交渉し直すを使ったか。
func (r *NegotiationRepository) RedoUsed(ctx context.Context, id uint64) (bool, error) {
	var b bool
	err := r.db.QueryRowContext(ctx, `SELECT buyer_redo_used FROM negotiations WHERE id = ?`, id).Scan(&b)
	return b, err
}
