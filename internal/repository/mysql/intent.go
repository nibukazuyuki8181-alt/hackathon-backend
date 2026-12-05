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

// IntentRepository は domain.IntentRepository の MySQL 実装。
// required_attributes / preferred_attributes には条件の並び（[{key,op,value}]）を JSON で保存する。
// 1行のまとめ（summary）は required_attributes と同じ JSON の中に持たせず、preferred と並べて保存する。
type IntentRepository struct {
	db *sql.DB
}

// NewIntentRepository を作る。
func NewIntentRepository(db *sql.DB) *IntentRepository { return &IntentRepository{db: db} }

// conditionsJSON は required_attributes に入れる形。まとめの文もここに持つ。
type conditionsJSON struct {
	Criteria []domain.Criterion `json:"criteria"`
	Summary  string             `json:"summary,omitempty"`
}

const intentColumns = `id, user_id, original_text, category_id, required_attributes, preferred_attributes, desired_condition, max_price, negotiation_style, status, created_at, updated_at`

func scanIntent(row interface{ Scan(...any) error }) (domain.Intent, error) {
	var it domain.Intent
	var req, pref []byte
	var cond, style, status string
	err := row.Scan(&it.ID, &it.UserID, &it.OriginalText, &it.Conditions.CategoryID, &req, &pref, &cond, &it.MaxPrice, &style, &status, &it.CreatedAt, &it.UpdatedAt)
	if err != nil {
		return it, err
	}
	var r conditionsJSON
	var p []domain.Criterion
	if err := json.Unmarshal(req, &r); err != nil {
		return it, fmt.Errorf("required_attributes: %w", err)
	}
	if err := json.Unmarshal(pref, &p); err != nil {
		return it, fmt.Errorf("preferred_attributes: %w", err)
	}
	it.Conditions.Required, it.Conditions.Preferred, it.Conditions.Summary = r.Criteria, p, r.Summary
	it.Conditions.DesiredCondition = domain.Condition(cond)
	it.NegotiationStyle, it.Status = domain.NegotiationStyle(style), domain.IntentStatus(status)
	return it, nil
}

func encodeConditions(c domain.IntentConditions) (req, pref []byte, err error) {
	if c.Required == nil {
		c.Required = []domain.Criterion{}
	}
	if c.Preferred == nil {
		c.Preferred = []domain.Criterion{}
	}
	if req, err = json.Marshal(conditionsJSON{Criteria: c.Required, Summary: c.Summary}); err != nil {
		return nil, nil, err
	}
	pref, err = json.Marshal(c.Preferred)
	return req, pref, err
}

// Create は保存して、マッチングの job を積む。
func (r *IntentRepository) Create(ctx context.Context, in domain.Intent) (domain.Intent, error) {
	req, pref, err := encodeConditions(in.Conditions)
	if err != nil {
		return domain.Intent{}, err
	}
	err = inTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO purchase_intents (user_id, original_text, category_id, required_attributes, preferred_attributes, desired_condition, max_price, negotiation_style, status)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			in.UserID, in.OriginalText, in.Conditions.CategoryID, req, pref, string(in.Conditions.DesiredCondition), in.MaxPrice, string(in.NegotiationStyle), string(in.Status))
		if err != nil {
			return fmt.Errorf("insert intent: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		in.ID = uint64(id)
		return enqueueJob(ctx, tx, "match_intent", in.ID)
	})
	return in, err
}

// Find は探しものと進行中の交渉を返す。
func (r *IntentRepository) Find(ctx context.Context, id uint64) (domain.Intent, error) {
	it, err := scanIntent(r.db.QueryRowContext(ctx, "SELECT "+intentColumns+" FROM purchase_intents WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Intent{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Intent{}, fmt.Errorf("find intent: %w", err)
	}
	var negID uint64
	err = r.db.QueryRowContext(ctx, `SELECT n.id FROM negotiations n JOIN matches m ON m.id = n.match_id
		WHERE m.purchase_intent_id = ? AND n.status IN ('running','agreed') ORDER BY n.id DESC LIMIT 1`, id).Scan(&negID)
	if err == nil {
		it.NegotiationID = &negID
	} else if !errors.Is(err, sql.ErrNoRows) {
		return it, fmt.Errorf("find negotiation: %w", err)
	}
	convs, err := r.activeConversations(ctx, `m.purchase_intent_id = ?`, id)
	if err != nil {
		return it, err
	}
	if c, ok := convs[id]; ok {
		it.ConversationID = &c
	}
	return it, nil
}

// activeConversations は、探しものごとの、いま有効なやりとり（いちばん新しいもの）を、1回の問い合わせで返す。
func (r *IntentRepository) activeConversations(ctx context.Context, where string, arg any) (map[uint64]uint64, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT m.purchase_intent_id, MAX(c.id) FROM conversations c
		JOIN negotiations n ON n.id = c.negotiation_id
		JOIN matches m ON m.id = n.match_id
		LEFT JOIN orders o ON o.id = c.order_id
		WHERE `+where+` AND `+activeConversation+` GROUP BY m.purchase_intent_id`, arg)
	if err != nil {
		return nil, fmt.Errorf("find conversations: %w", err)
	}
	defer rows.Close()
	out := map[uint64]uint64{}
	for rows.Next() {
		var intentID, convID uint64
		if err := rows.Scan(&intentID, &convID); err != nil {
			return nil, err
		}
		out[intentID] = convID
	}
	return out, rows.Err()
}

// ListByUser は、削除していない自分の探しものを新しい順に返す。
func (r *IntentRepository) ListByUser(ctx context.Context, userID uint64) ([]domain.Intent, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT "+intentColumns+" FROM purchase_intents WHERE user_id = ? AND status <> 'deleted' ORDER BY created_at DESC, id DESC", userID)
	if err != nil {
		return nil, fmt.Errorf("list intents: %w", err)
	}
	defer rows.Close()
	var out []domain.Intent
	for rows.Next() {
		it, err := scanIntent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	// 一覧でも conversation_id を返す。探しものごとに問い合わせず、その人の分をまとめて1回で読む
	convs, err := r.activeConversations(ctx, `c.buyer_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if c, ok := convs[out[i].ID]; ok {
			out[i].ConversationID = &c
		}
	}
	return out, nil
}

// Update は探しものを変える。
func (r *IntentRepository) Update(ctx context.Context, id uint64, ch domain.IntentChanges, rematch bool) error {
	var sets []string
	var args []any
	if ch.OriginalText != nil {
		sets, args = append(sets, "original_text = ?"), append(args, *ch.OriginalText)
	}
	if ch.Conditions != nil {
		req, pref, err := encodeConditions(*ch.Conditions)
		if err != nil {
			return err
		}
		sets = append(sets, "category_id = ?", "required_attributes = ?", "preferred_attributes = ?", "desired_condition = ?")
		args = append(args, ch.Conditions.CategoryID, req, pref, string(ch.Conditions.DesiredCondition))
	}
	if ch.MaxPrice != nil {
		sets, args = append(sets, "max_price = ?"), append(args, *ch.MaxPrice)
	}
	if ch.NegotiationStyle != nil {
		sets, args = append(sets, "negotiation_style = ?"), append(args, string(*ch.NegotiationStyle))
	}
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		if len(sets) > 0 {
			if _, err := tx.ExecContext(ctx, "UPDATE purchase_intents SET "+strings.Join(sets, ", ")+" WHERE id = ?", append(args, id)...); err != nil {
				return fmt.Errorf("update intent: %w", err)
			}
		}
		if ch.Paused != nil {
			// 停止・再開は、募集中と停止中のあいだだけ（交渉中は状態を変えない）
			from, to := "active", "paused"
			if !*ch.Paused {
				from, to = "paused", "active"
			}
			if _, err := tx.ExecContext(ctx, `UPDATE purchase_intents SET status = ? WHERE id = ? AND status = ?`, to, id, from); err != nil {
				return fmt.Errorf("pause intent: %w", err)
			}
		}
		if ch.Conditions != nil || ch.MaxPrice != nil {
			if err := forgetJudgements(ctx, tx, "purchase_intent_id", id); err != nil {
				return err
			}
		}
		if rematch {
			return enqueueJob(ctx, tx, "match_intent", id)
		}
		return nil
	})
}

// Delete は削除済みにし、進行中の交渉を取り消して、相手の商品を募集中に戻す（相手に知らせ、探し直しの job を積む）。
func (r *IntentRepository) Delete(ctx context.Context, id uint64) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		var status string
		if err := tx.QueryRowContext(ctx, `SELECT status FROM purchase_intents WHERE id = ? FOR UPDATE`, id).Scan(&status); err != nil {
			return fmt.Errorf("lock intent: %w", err)
		}
		if status == string(domain.IntentFulfilled) {
			return domain.ErrConflict
		}
		if _, err := tx.ExecContext(ctx, `UPDATE purchase_intents SET status = 'deleted' WHERE id = ?`, id); err != nil {
			return fmt.Errorf("delete intent: %w", err)
		}
		// 進行中の交渉を取り消し、相手（出品）に知らせて、募集中に戻して探し直させる
		return cancelOpenNegotiations(ctx, tx, "m.purchase_intent_id = ?", id, "n.seller_id")
	})
}

// CountCreatedSince は、since 以降に登録した数。
func (r *IntentRepository) CountCreatedSince(ctx context.Context, userID uint64, since time.Time) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM purchase_intents WHERE user_id = ? AND created_at >= ?`, userID, since.UTC()).Scan(&n)
	return n, err
}
