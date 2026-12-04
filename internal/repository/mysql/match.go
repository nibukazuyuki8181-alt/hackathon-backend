package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// MatchRepository は domain.MatchRepository の MySQL 実装。
type MatchRepository struct {
	db    *sql.DB
	items *ItemRepository
}

// NewMatchRepository を作る。
func NewMatchRepository(db *sql.DB) *MatchRepository {
	return &MatchRepository{db: db, items: NewItemRepository(db)}
}

// idList は、数値の ID を SQL の IN に入れる形にする（数値だけなので埋め込んでよい）。
func idList(ids []uint32) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatUint(uint64(id), 10)
	}
	return strings.Join(parts, ", ")
}

// ruledOut は「その組み合わせ（matches の行 m）は、もう候補にならない」という条件。
// 外すのは、不一致・金額が重ならない・閉じた組み合わせと、交渉の記録がある組み合わせだけ。
// 一致・一致の可能性ありの判定が残っている組み合わせ（相手がほかで交渉中だった など）は、候補に残す。
const ruledOut = `(m.status IN ('no_match','no_overlap','closed') OR EXISTS (SELECT 1 FROM negotiations n WHERE n.match_id = m.id))`

// avoiding は「2人のどちらかが、相手を避ける設定（user_blocks）をしている」という条件。
// 通報のときに「この相手とは今後取引しない」を選んだ組み合わせは、どちら向きでも交渉の相手にしない。
func avoiding(a, b string) string {
	return "EXISTS (SELECT 1 FROM user_blocks ub WHERE (ub.blocker_id = " + a + " AND ub.blocked_id = " + b + ") OR (ub.blocker_id = " + b + " AND ub.blocked_id = " + a + "))"
}

// demoUser は「その利用者がテスト用アカウント」という条件。テスト用アカウントどうしは組み合わせない
// （用意した相手役のデータが、来場者を待たずに互いに売れてしまわないように）。
func demoUser(id string) string {
	return "EXISTS (SELECT 1 FROM users u WHERE u.id = " + id + " AND u.is_demo = TRUE)"
}

// CandidateIntents は、出品に合いそうな探しものを、登録の早い順に最大 limit 件。
func (r *MatchRepository) CandidateIntents(ctx context.Context, item domain.Item, categoryIDs []uint32, limit int) ([]domain.Intent, error) {
	if len(categoryIDs) == 0 {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT `+intentColumns+` FROM purchase_intents pi
		WHERE pi.status = 'active' AND pi.category_id IN (`+idList(categoryIDs)+`) AND pi.user_id <> ?
		  AND NOT EXISTS (SELECT 1 FROM matches m WHERE m.item_id = ? AND m.purchase_intent_id = pi.id AND `+ruledOut+`)
		  AND NOT (`+demoUser("pi.user_id")+` AND `+demoUser("?")+`)
		  AND NOT `+avoiding("pi.user_id", strconv.FormatUint(item.OwnerID, 10))+`
		ORDER BY pi.created_at, pi.id
		LIMIT ?`, item.OwnerID, item.ID, item.OwnerID, limit)
	if err != nil {
		return nil, fmt.Errorf("candidate intents: %w", err)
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
	return out, rows.Err()
}

// CandidateItems は、探しものに合いそうな出品を、出品の早い順に最大 limit 件。
func (r *MatchRepository) CandidateItems(ctx context.Context, intent domain.Intent, categoryIDs []uint32, limit int) ([]domain.ItemDetail, error) {
	if len(categoryIDs) == 0 {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT i.id FROM items i
		WHERE i.status = 'active' AND i.accept_offers = TRUE AND i.min_price IS NOT NULL AND i.category_id IN (`+idList(categoryIDs)+`) AND i.owner_id <> ?
		  AND NOT EXISTS (SELECT 1 FROM matches m WHERE m.purchase_intent_id = ? AND m.item_id = i.id AND `+ruledOut+`)
		  AND NOT (`+demoUser("i.owner_id")+` AND `+demoUser("?")+`)
		  AND NOT `+avoiding("i.owner_id", strconv.FormatUint(intent.UserID, 10))+`
		ORDER BY i.created_at, i.id
		LIMIT ?`, intent.UserID, intent.ID, intent.UserID, limit)
	if err != nil {
		return nil, fmt.Errorf("candidate items: %w", err)
	}
	var ids []uint64
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	out := make([]domain.ItemDetail, 0, len(ids))
	for _, id := range ids {
		d, err := r.items.FindDetail(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// SaveMatch は判定を保存する。同じ組み合わせがすでにあれば、その id を返す。
func (r *MatchRepository) SaveMatch(ctx context.Context, itemID, intentID uint64, j domain.MatchJudgement) (uint64, error) {
	keys, err := json.Marshal(j.UnconfirmedKeys)
	if err != nil {
		return 0, err
	}
	if _, err := r.db.ExecContext(ctx, `
		INSERT INTO matches (item_id, purchase_intent_id, status, unconfirmed_keys, preferred_hits, reason) VALUES (?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE id = id`, itemID, intentID, string(j.Status), keys, j.PreferredHits, nullString(j.Reason)); err != nil {
		return 0, fmt.Errorf("save match: %w", err)
	}
	var id uint64
	err = r.db.QueryRowContext(ctx, `SELECT id FROM matches WHERE item_id = ? AND purchase_intent_id = ?`, itemID, intentID).Scan(&id)
	return id, err
}

// StoredJudgement は、その組み合わせに残っている「一致」「一致の可能性あり」の判定（なければ ok=false）。
func (r *MatchRepository) StoredJudgement(ctx context.Context, itemID, intentID uint64) (domain.MatchJudgement, bool, error) {
	var j domain.MatchJudgement
	var status string
	var keys []byte
	var reason sql.NullString
	err := r.db.QueryRowContext(ctx, `SELECT status, unconfirmed_keys, preferred_hits, reason FROM matches
		WHERE item_id = ? AND purchase_intent_id = ? AND status IN ('match','possible')`, itemID, intentID).Scan(&status, &keys, &j.PreferredHits, &reason)
	if errors.Is(err, sql.ErrNoRows) {
		return j, false, nil
	}
	if err != nil {
		return j, false, fmt.Errorf("stored judgement: %w", err)
	}
	j.Status, j.Reason = domain.MatchStatus(status), reason.String
	_ = json.Unmarshal(keys, &j.UnconfirmedKeys)
	if j.UnconfirmedKeys == nil {
		j.UnconfirmedKeys = []string{}
	}
	return j, true, nil
}

// StartNegotiation は、出品と探しものの両方が募集中なら交渉中にし、交渉を作って最初の1手（購入者側）の job を積む。
func (r *MatchRepository) StartNegotiation(ctx context.Context, c domain.Candidate, maxRounds int) (uint64, bool, error) {
	var negID uint64
	ok := false
	err := inTx(ctx, r.db, func(tx *sql.Tx) error {
		// 行のロックは、いつも 出品 → 探しもの の順で取る（逆順で取るとデッドロックになりうる）
		var itemStatus string
		var acceptOffers bool
		var ownerID uint64
		if err := tx.QueryRowContext(ctx, `SELECT status, accept_offers, owner_id FROM items WHERE id = ? FOR UPDATE`, c.ItemID).Scan(&itemStatus, &acceptOffers, &ownerID); err != nil {
			return fmt.Errorf("lock item: %w", err)
		}
		var intentStatus string
		var buyerID uint64
		if err := tx.QueryRowContext(ctx, `SELECT status, user_id FROM purchase_intents WHERE id = ? FOR UPDATE`, c.IntentID).Scan(&intentStatus, &buyerID); err != nil {
			return fmt.Errorf("lock intent: %w", err)
		}
		if itemStatus != "active" || !acceptOffers || intentStatus != "active" {
			return nil
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO negotiations (match_id, item_id, buyer_id, seller_id, status, round, max_rounds, next_turn)
			VALUES (?, ?, ?, ?, 'running', 0, ?, 'buyer')`, c.MatchID, c.ItemID, buyerID, ownerID, maxRounds)
		if isDuplicate(err) {
			return nil // この組み合わせはもう交渉したことがある
		}
		if err != nil {
			return fmt.Errorf("insert negotiation: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		negID = uint64(id)
		if _, err := tx.ExecContext(ctx, `UPDATE items SET status = 'negotiating', version = version + 1 WHERE id = ?`, c.ItemID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE purchase_intents SET status = 'negotiating' WHERE id = ?`, c.IntentID); err != nil {
			return err
		}
		ok = true
		if err := notify(ctx, tx, ownerID, string(domain.NotifyBuyerFound), negID); err != nil {
			return err
		}
		if err := notify(ctx, tx, buyerID, string(domain.NotifyItemFound), negID); err != nil {
			return err
		}
		return enqueueJob(ctx, tx, string(domain.JobNegotiateTurn), negID)
	})
	return negID, ok, err
}

// CountRunningNegotiations は、進行中（running）の交渉の数。
func (r *MatchRepository) CountRunningNegotiations(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM negotiations WHERE status = 'running'`).Scan(&n)
	return n, err
}
