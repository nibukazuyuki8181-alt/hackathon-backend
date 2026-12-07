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

// Find は探しものと、並んでいる候補（進行中の交渉）を返す。
func (r *IntentRepository) Find(ctx context.Context, id uint64) (domain.Intent, error) {
	it, err := scanIntent(r.db.QueryRowContext(ctx, "SELECT "+intentColumns+" FROM purchase_intents WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Intent{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Intent{}, fmt.Errorf("find intent: %w", err)
	}
	cands, err := r.candidates(ctx, `m.purchase_intent_id = ?`, id)
	if err != nil {
		return it, err
	}
	setCandidates(&it, cands[id])
	convs, err := r.activeConversations(ctx, `m.purchase_intent_id = ?`, id)
	if err != nil {
		return it, err
	}
	if c, ok := convs[id]; ok {
		it.ConversationID = &c
	}
	return it, nil
}

// candidates は、探しものごとの、進行中の交渉（候補）を、1回の問い合わせで返す。
// 並びは、金額がまとまったもの → 相談中、それぞれ新しい順。
func (r *IntentRepository) candidates(ctx context.Context, where string, arg any) (map[uint64][]domain.IntentCandidate, error) {
	// liked は、購入者（探しものの本人）自身のいいねだけを見る
	rows, err := r.db.QueryContext(ctx, `SELECT m.purchase_intent_id, n.id, n.status, i.id, i.name,
		COALESCE((SELECT object_name FROM item_images im WHERE im.item_id = i.id ORDER BY sort_order LIMIT 1), ''),
		n.agreed_price, n.expires_at,
		EXISTS(SELECT 1 FROM item_likes l WHERE l.user_id = n.buyer_id AND l.item_id = i.id)
		FROM negotiations n
		JOIN matches m ON m.id = n.match_id
		JOIN items i ON i.id = n.item_id
		WHERE `+where+` AND n.status IN ('running','agreed')
		ORDER BY n.status = 'agreed' DESC, n.id DESC`, arg)
	if err != nil {
		return nil, fmt.Errorf("find candidates: %w", err)
	}
	defer rows.Close()
	out := map[uint64][]domain.IntentCandidate{}
	for rows.Next() {
		var intentID uint64
		var c domain.IntentCandidate
		var status string
		var agreed sql.NullInt64
		var expires sql.NullTime
		if err := rows.Scan(&intentID, &c.NegotiationID, &status, &c.ItemID, &c.ItemName, &c.ItemImage, &agreed, &expires, &c.Liked); err != nil {
			return nil, err
		}
		c.Status = domain.NegotiationStatus(status)
		// 金額と期限は、まとまっているときだけ
		if c.Status == domain.NegAgreed {
			if agreed.Valid {
				p := uint32(agreed.Int64)
				c.AgreedPrice = &p
			}
			if expires.Valid {
				t := expires.Time
				c.ExpiresAt = &t
			}
		}
		out[intentID] = append(out[intentID], c)
	}
	return out, rows.Err()
}

// setCandidates は、候補と、互換のための negotiation_id（進行中の交渉のうち、いちばん新しいもの）を入れる。
func setCandidates(it *domain.Intent, cands []domain.IntentCandidate) {
	it.Candidates = cands
	if it.Candidates == nil {
		it.Candidates = []domain.IntentCandidate{}
	}
	var latest uint64
	for _, c := range cands {
		if c.NegotiationID > latest {
			latest = c.NegotiationID
		}
	}
	if latest != 0 {
		it.NegotiationID = &latest
	}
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
	// 一覧でも、候補と conversation_id を返す。探しものごとに問い合わせず、その人の分をまとめて1回で読む
	cands, err := r.candidates(ctx, `n.buyer_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	convs, err := r.activeConversations(ctx, `c.buyer_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	for i := range out {
		setCandidates(&out[i], cands[out[i].ID])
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
		// 行のロックは 探しもの → 交渉 の順で取る（交渉の開始・購入と同じ順）
		var status string
		if err := tx.QueryRowContext(ctx, `SELECT status FROM purchase_intents WHERE id = ? FOR UPDATE`, id).Scan(&status); err != nil {
			return fmt.Errorf("lock intent: %w", err)
		}
		if len(sets) > 0 {
			if _, err := tx.ExecContext(ctx, "UPDATE purchase_intents SET "+strings.Join(sets, ", ")+" WHERE id = ?", append(args, id)...); err != nil {
				return fmt.Errorf("update intent: %w", err)
			}
		}
		if ch.Paused != nil {
			// 停止・再開は、募集中と停止中のあいだだけ
			from, to := "active", "paused"
			if !*ch.Paused {
				from, to = "paused", "active"
			}
			if _, err := tx.ExecContext(ctx, `UPDATE purchase_intents SET status = ? WHERE id = ? AND status = ?`, to, id, from); err != nil {
				return fmt.Errorf("pause intent: %w", err)
			}
		}
		// 進行中の交渉を、変更に合わせて取り消す（組み合わせは閉じない。判定し直して、もう一度交渉できる）。
		// 相手の商品には、空いた枠でほかの相手を探させる。出品者には知らせない（出品者に見せるのは人数だけ）
		suspend := endOptions{keepPair: true, reason: domain.EndChanged, rematchItems: true}
		switch {
		case ch.Conditions != nil || (ch.Paused != nil && *ch.Paused):
			// 条件を変えた・探すのを止めた: すべて取り消す
			if _, err := endNegotiations(ctx, tx, "m.purchase_intent_id = ?", []any{id}, suspend); err != nil {
				return err
			}
		case ch.MaxPrice != nil:
			// 「これ以下なら買う」を下げた: まとまっていた金額が新しい上限を超えるものだけ取り消す。
			// 相談中のものは続ける（審判は、次の1手から新しい上限で確かめる）
			if _, err := endNegotiations(ctx, tx, "m.purchase_intent_id = ? AND n.status = 'agreed' AND n.agreed_price > ?", []any{id, *ch.MaxPrice}, suspend); err != nil {
				return err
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

// Delete は削除済みにし、進行中の交渉をすべて取り消す（相手の商品には、空いた枠でほかの相手を探す job を積む。出品者には知らせない）。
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
		// 進行中の交渉をすべて取り消し、相手の出品には、空いた枠でほかの相手を探させる（出品者には知らせない）
		_, err := endNegotiations(ctx, tx, "m.purchase_intent_id = ?", []any{id},
			endOptions{reason: domain.EndChanged, rematchItems: true})
		return err
	})
}

// CountCreatedSince は、since 以降に登録した数。
func (r *IntentRepository) CountCreatedSince(ctx context.Context, userID uint64, since time.Time) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM purchase_intents WHERE user_id = ? AND created_at >= ?`, userID, since.UTC()).Scan(&n)
	return n, err
}
