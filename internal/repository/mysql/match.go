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
// 一致・一致の可能性ありの判定が残っている組み合わせ（相手の枠が埋まっていた など）は、候補に残す。
// 条件を変えた・止めたために取り消してあった交渉（cancelled で、組み合わせは閉じていない）は、記録に数えない（判定し直して、もう一度交渉できる）。
// 削除・売り切れ・ほかの商品を買った、で取り消した交渉は、組み合わせを閉じてある（closed）ので外れる。
const ruledOut = `(m.status IN ('no_match','no_overlap','closed') OR EXISTS (SELECT 1 FROM negotiations n WHERE n.match_id = m.id AND n.status <> 'cancelled'))`

// openOfIntent は、その探しものの進行中（running / agreed）の交渉の数（空き枠の判定に使う）。
// 探しもの側は、まとまった候補（agreed）も枠に数える（「探す」タブに並べる候補の数の上限なので）。
func openOfIntent(id string) string {
	return "(SELECT COUNT(*) FROM negotiations n2 JOIN matches m2 ON m2.id = n2.match_id WHERE m2.purchase_intent_id = " + id + " AND n2.status IN ('running','agreed'))"
}

// openOfItem は、その出品の相談中（running）の交渉の数（空き枠の判定に使う）。
// 出品側は、まとまった交渉（agreed）を枠に数えない（12/8）。購入の期限がないので、買われないまま残った候補が
// 枠を埋め続けると、その出品は新しい購入希望者と交渉を始められなくなる。買えるのは一番早く購入した人なので、
// まとまった交渉が何件あっても売り買いは壊れない。
func openOfItem(id string) string {
	return "(SELECT COUNT(*) FROM negotiations n2 WHERE n2.item_id = " + id + " AND n2.status = 'running')"
}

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

// judgedPair は「その組み合わせ（matches の行 m）に、使える「一致」「一致の可能性あり」の判定が残っている」という条件（StoredJudgement と同じ）。
const judgedPair = `(m.status IN ('match','possible') AND NOT EXISTS (SELECT 1 FROM negotiations n WHERE n.match_id = m.id AND n.status = 'cancelled'))`

// EligibleItems は、探しものの相手になりうる出品（枠が空いているもの）のすべてを、出品の早い順に。分類では絞らない。
// もう候補にならない組み合わせも、RuledOut を立てて返す（類似度の順位に数えるため）。
func (r *MatchRepository) EligibleItems(ctx context.Context, intent domain.Intent, perItem int) ([]domain.EligibleItem, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT i.id, i.category_id, i.min_price, i.`+"`condition`"+`, i.created_at,
		  EXISTS (SELECT 1 FROM matches m WHERE m.purchase_intent_id = ? AND m.item_id = i.id AND `+judgedPair+`),
		  EXISTS (SELECT 1 FROM matches m WHERE m.purchase_intent_id = ? AND m.item_id = i.id AND `+ruledOut+`)
		FROM items i
		WHERE i.status = 'active' AND i.accept_offers = TRUE AND i.min_price IS NOT NULL AND i.owner_id <> ?
		  AND NOT (`+demoUser("i.owner_id")+` AND `+demoUser("?")+`)
		  AND NOT `+avoiding("i.owner_id", strconv.FormatUint(intent.UserID, 10))+`
		  AND `+openOfItem("i.id")+` < ?
		ORDER BY i.created_at, i.id`, intent.ID, intent.ID, intent.UserID, intent.UserID, perItem)
	if err != nil {
		return nil, fmt.Errorf("eligible items: %w", err)
	}
	defer rows.Close()
	var out []domain.EligibleItem
	for rows.Next() {
		var e domain.EligibleItem
		var cond string
		if err := rows.Scan(&e.ID, &e.CategoryID, &e.MinPrice, &cond, &e.RegisteredAt, &e.Judged, &e.RuledOut); err != nil {
			return nil, err
		}
		e.Condition = domain.Condition(cond)
		out = append(out, e)
	}
	return out, rows.Err()
}

// EligibleIntents は、出品の相手になりうる探しもの（枠が空いているもの）のすべてを、登録の早い順に。分類では絞らない。
func (r *MatchRepository) EligibleIntents(ctx context.Context, item domain.Item, perIntent int) ([]domain.EligibleIntent, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT pi.id, pi.category_id, pi.max_price, pi.desired_condition, pi.created_at,
		  EXISTS (SELECT 1 FROM matches m WHERE m.item_id = ? AND m.purchase_intent_id = pi.id AND `+judgedPair+`),
		  EXISTS (SELECT 1 FROM matches m WHERE m.item_id = ? AND m.purchase_intent_id = pi.id AND `+ruledOut+`)
		FROM purchase_intents pi
		WHERE pi.status = 'active' AND pi.user_id <> ?
		  AND NOT (`+demoUser("pi.user_id")+` AND `+demoUser("?")+`)
		  AND NOT `+avoiding("pi.user_id", strconv.FormatUint(item.OwnerID, 10))+`
		  AND `+openOfIntent("pi.id")+` < ?
		ORDER BY pi.created_at, pi.id`, item.ID, item.ID, item.OwnerID, item.OwnerID, perIntent)
	if err != nil {
		return nil, fmt.Errorf("eligible intents: %w", err)
	}
	defer rows.Close()
	var out []domain.EligibleIntent
	for rows.Next() {
		var e domain.EligibleIntent
		var cond string
		if err := rows.Scan(&e.ID, &e.CategoryID, &e.MaxPrice, &cond, &e.RegisteredAt, &e.Judged, &e.RuledOut); err != nil {
			return nil, err
		}
		e.DesiredCondition = domain.Condition(cond)
		out = append(out, e)
	}
	return out, rows.Err()
}

// SaveMatch は判定を保存する。同じ組み合わせがすでにあれば、その id を返す（判定は書きかえない）。
// ただし、条件を変えた・止めたために取り消してあった組み合わせ（cancelled の交渉があり、閉じていない）は、判定し直した結果に書きかえる。
func (r *MatchRepository) SaveMatch(ctx context.Context, itemID, intentID uint64, j domain.MatchJudgement) (uint64, error) {
	keys, err := json.Marshal(j.UnconfirmedKeys)
	if err != nil {
		return 0, err
	}
	// 点数・類似度は、採点した組み合わせだけ（Go のふるいで決めた判定・前の方式の判定は NULL）
	var score, sim any
	if j.Scored {
		score, sim = j.Score, j.Similarity
	}
	if _, err := r.db.ExecContext(ctx, `
		INSERT INTO matches (item_id, purchase_intent_id, status, score, similarity, unconfirmed_keys, preferred_hits, reason) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE id = id`, itemID, intentID, string(j.Status), score, sim, keys, j.PreferredHits, nullString(j.Reason)); err != nil {
		return 0, fmt.Errorf("save match: %w", err)
	}
	if _, err := r.db.ExecContext(ctx, `
		UPDATE matches m SET m.status = ?, m.score = ?, m.similarity = ?, m.unconfirmed_keys = ?, m.preferred_hits = ?, m.reason = ?
		WHERE m.item_id = ? AND m.purchase_intent_id = ? AND m.status <> 'closed'
		  AND EXISTS (SELECT 1 FROM negotiations n WHERE n.match_id = m.id AND n.status = 'cancelled')`,
		string(j.Status), score, sim, keys, j.PreferredHits, nullString(j.Reason), itemID, intentID); err != nil {
		return 0, fmt.Errorf("save match again: %w", err)
	}
	var id uint64
	err = r.db.QueryRowContext(ctx, `SELECT id FROM matches WHERE item_id = ? AND purchase_intent_id = ?`, itemID, intentID).Scan(&id)
	return id, err
}

// StoredJudgement は、その組み合わせに残っている「一致」「一致の可能性あり」の判定（なければ ok=false）。
// 条件を変えた・止めたために取り消してあった組み合わせ（cancelled の交渉がある）の判定は、古い内容で出したものなので使わない。
func (r *MatchRepository) StoredJudgement(ctx context.Context, itemID, intentID uint64) (domain.MatchJudgement, bool, error) {
	var j domain.MatchJudgement
	var status string
	var keys []byte
	var reason sql.NullString
	var score sql.NullInt64
	var sim sql.NullFloat64
	err := r.db.QueryRowContext(ctx, `SELECT m.status, m.score, m.similarity, m.unconfirmed_keys, m.preferred_hits, m.reason FROM matches m
		WHERE m.item_id = ? AND m.purchase_intent_id = ? AND `+judgedPair, itemID, intentID).Scan(&status, &score, &sim, &keys, &j.PreferredHits, &reason)
	if errors.Is(err, sql.ErrNoRows) {
		return j, false, nil
	}
	if err != nil {
		return j, false, fmt.Errorf("stored judgement: %w", err)
	}
	j.Status, j.Reason = domain.MatchStatus(status), reason.String
	// 前の方式で判定した組み合わせ（点数がない）は、基準点ちょうどとして並べる
	j.Score, j.Scored, j.Similarity = domain.DefaultMatchMinScore, score.Valid, sim.Float64
	if score.Valid {
		j.Score = int(score.Int64)
	}
	_ = json.Unmarshal(keys, &j.UnconfirmedKeys)
	if j.UnconfirmedKeys == nil {
		j.UnconfirmedKeys = []string{}
	}
	return j, true, nil
}

// StartNegotiation は、出品と探しものの両方が募集中で、どちらにも空き枠があれば、交渉を作って最初の1手（購入者側）の job を積む。
// 出品・探しものの状態は変えない（募集中のまま。空き枠は、進行中の交渉の数で判定する）。
func (r *MatchRepository) StartNegotiation(ctx context.Context, c domain.Candidate, maxRounds int, limits domain.MatchLimits) (uint64, domain.StartResult, error) {
	limits = limits.OrDefault()
	var negID uint64
	result := domain.StartUnavailable
	start := func(tx *sql.Tx) error {
		negID, result = 0, domain.StartUnavailable
		// 行のロックは、いつも 出品 → 探しもの → 交渉 の順で取る（逆順で取るとデッドロックになりうる）。
		// 交渉を始めるのは、この2つのロックを持っているときだけなので、下で数える進行中の交渉は、この間に増えない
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
		var itemOpen, itemAgreed, intentOpen int
		if err := tx.QueryRowContext(ctx, `SELECT `+openOfItem("?")+`, (SELECT COUNT(*) FROM negotiations n2 WHERE n2.item_id = ? AND n2.status = 'agreed'), `+openOfIntent("?"),
			c.ItemID, c.ItemID, c.IntentID).Scan(&itemOpen, &itemAgreed, &intentOpen); err != nil {
			return fmt.Errorf("count open negotiations: %w", err)
		}
		if intentOpen >= limits.PerIntent {
			result = domain.StartIntentFull
			return nil
		}
		if itemOpen >= limits.PerItem {
			result = domain.StartItemFull
			return nil
		}
		// 組み合わせが「一致」「一致の可能性あり」のときだけ（閉じた・不一致になった組み合わせでは始めない）
		var matchStatus string
		err := tx.QueryRowContext(ctx, `SELECT status FROM matches WHERE id = ? AND item_id = ? AND purchase_intent_id = ?`, c.MatchID, c.ItemID, c.IntentID).Scan(&matchStatus)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("find match: %w", err)
		}
		if matchStatus != string(domain.MatchYes) && matchStatus != string(domain.MatchPossible) {
			return nil
		}
		var oldID uint64
		var oldStatus string
		err = tx.QueryRowContext(ctx, `SELECT id, status FROM negotiations WHERE match_id = ? FOR UPDATE`, c.MatchID).Scan(&oldID, &oldStatus)
		switch {
		case errors.Is(err, sql.ErrNoRows):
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
		case err != nil:
			return fmt.Errorf("find negotiation: %w", err)
		case oldStatus == string(domain.NegCancelled):
			// 条件を変えた・止めたために取り消してあった交渉を、最初からやり直す（1つの組み合わせに交渉は1つ。前の発言は消す）
			if _, err := tx.ExecContext(ctx, `DELETE FROM negotiation_messages WHERE negotiation_id = ?`, oldID); err != nil {
				return fmt.Errorf("clear messages: %w", err)
			}
			// 取り消す前に積まれて、まだ動いていない1手の job は消す（下で積み直す。同じ交渉の job が2本にならないように）
			if _, err := tx.ExecContext(ctx, `DELETE FROM jobs WHERE type = ? AND ref_id = ? AND status = 'pending'`, string(domain.JobNegotiateTurn), oldID); err != nil {
				return fmt.Errorf("clear turn jobs: %w", err)
			}
			if _, err := tx.ExecContext(ctx, `UPDATE negotiations SET status = 'running', round = 0, max_rounds = ?, next_turn = 'buyer',
				agreed_price = NULL, agreement_reason = NULL, expires_at = NULL, buyer_approved_at = NULL, seller_approved_at = NULL,
				buyer_redo_used = FALSE, last_activity_at = UTC_TIMESTAMP(3) WHERE id = ?`, maxRounds, oldID); err != nil {
				return fmt.Errorf("restart negotiation: %w", err)
			}
			negID = oldID
		default:
			return nil // この組み合わせはもう交渉したことがある
		}
		result = domain.StartOK
		// 「見つかりました」のお知らせは、その出品・探しものの最初の1件だけ（2件目からは、人数・件数が増えるだけ）。
		// 出品は、まとまった交渉を枠に数えないが、お知らせでは数える（まとまった人がいる間は、もう知らせてある）
		if itemOpen+itemAgreed == 0 {
			if err := notify(ctx, tx, ownerID, string(domain.NotifyBuyerFound), negID); err != nil {
				return err
			}
		}
		if intentOpen == 0 {
			if err := notify(ctx, tx, buyerID, string(domain.NotifyItemFound), negID); err != nil {
				return err
			}
		}
		return enqueueJob(ctx, tx, string(domain.JobNegotiateTurn), negID)
	}
	// 両側から同時に始めると、ロックの待ち合わせがデッドロックになり、MySQL が片方を取り消すことがある。
	// 購入（Approve）と同じく、やり直す（やり直した側は、枠が埋まった などの決まった答えになる）
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if err = inTx(ctx, r.db, start); !isDeadlock(err) {
			break
		}
	}
	if err != nil {
		return 0, domain.StartUnavailable, err
	}
	return negID, result, nil
}

// CountRunningNegotiations は、進行中（running）の交渉の数。
func (r *MatchRepository) CountRunningNegotiations(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM negotiations WHERE status = 'running'`).Scan(&n)
	return n, err
}
