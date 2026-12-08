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

// ItemRepository は domain.ItemRepository の MySQL 実装。
type ItemRepository struct {
	db *sql.DB
}

// NewItemRepository を作る。
func NewItemRepository(db *sql.DB) *ItemRepository { return &ItemRepository{db: db} }

const itemColumns = "id, owner_id, category_id, name, `condition`, description, knowledge, min_price, negotiation_style, shipping_method, shipping_payer, status, accept_offers, version, created_at, updated_at, restriction_code, restriction_confirmed_at, " +
	"EXISTS (SELECT 1 FROM item_notes nt WHERE nt.item_id = items.id AND nt.kind = 'request' AND nt.resolved_at IS NULL), " +
	// 進行中の交渉の相手の人数: 金額を相談中（running）と、金額がまとまって購入を待っている（agreed）。
	// 交渉の件数ではなく、購入者の重複を除いた人数（同じ人が探しものを複数持っていても1人）
	"(SELECT COUNT(DISTINCT ng.buyer_id) FROM negotiations ng WHERE ng.item_id = items.id AND ng.status = 'running'), " +
	"(SELECT COUNT(DISTINCT ng.buyer_id) FROM negotiations ng WHERE ng.item_id = items.id AND ng.status = 'agreed')"

func scanItem(row interface{ Scan(...any) error }) (domain.Item, error) {
	var it domain.Item
	var cond, style, status, ship, payer string
	var desc, knowledge, restriction sql.NullString
	var minPrice sql.NullInt64
	var confirmed sql.NullTime
	err := row.Scan(&it.ID, &it.OwnerID, &it.CategoryID, &it.Name, &cond, &desc, &knowledge, &minPrice, &style, &ship, &payer, &status, &it.AcceptOffers, &it.Version, &it.CreatedAt, &it.UpdatedAt,
		&restriction, &confirmed, &it.HasRequest, &it.NegotiatingCount, &it.MatchedCount)
	it.RestrictionCode = domain.RestrictionCode(restriction.String)
	if confirmed.Valid {
		t := confirmed.Time
		it.RestrictionConfirmedAt = &t
	}
	it.ShippingMethod, it.ShippingPayer = domain.ShippingMethod(ship), domain.ShippingPayer(payer)
	it.Knowledge = knowledge.String
	if minPrice.Valid {
		v := uint32(minPrice.Int64)
		it.MinPrice = &v
	}
	it.Condition, it.NegotiationStyle, it.Status, it.Description = domain.Condition(cond), domain.NegotiationStyle(style), domain.ItemStatus(status), desc.String
	return it, err
}

func insertAttributes(ctx context.Context, tx *sql.Tx, itemID uint64, attrs []domain.Attribute) error {
	for _, a := range attrs {
		var src any
		if a.Source != nil {
			src = string(*a.Source)
		}
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO item_attributes (item_id, `key`, value, verification_status, source) VALUES (?, ?, ?, ?, ?)",
			itemID, a.Key, a.Value, string(a.Status), src); err != nil {
			return fmt.Errorf("insert attribute: %w", err)
		}
	}
	return nil
}

// syncPSERequest は、電池を内蔵する製品の「PSE マークを確かめたい」というお願い（item_notes の request）を、項目に合わせる。
// PSE マークの項目が未確認ならお願いを出し（まだなければ）、確かめられたら片づける。項目がなければ何もしない。
func syncPSERequest(ctx context.Context, tx *sql.Tx, itemID uint64, attrs []domain.Attribute) error {
	for _, a := range attrs {
		if a.Key != domain.PSEMarkKey {
			continue
		}
		if a.Value != nil && a.Status != domain.StatusUnknown {
			_, err := tx.ExecContext(ctx, `UPDATE item_notes SET resolved_at = UTC_TIMESTAMP(3) WHERE item_id = ? AND kind = 'request' AND resolved_at IS NULL
				AND JSON_UNQUOTE(JSON_EXTRACT(body, '$.key')) = ?`, itemID, domain.PSEMarkKey)
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO item_notes (item_id, kind, body)
			SELECT ?, 'request', JSON_OBJECT('key', ?, 'reason', 'battery', 'photo', 'label') FROM DUAL
			WHERE NOT EXISTS (SELECT 1 FROM item_notes WHERE item_id = ? AND kind = 'request' AND resolved_at IS NULL
				AND JSON_UNQUOTE(JSON_EXTRACT(body, '$.key')) = ?)`, itemID, domain.PSEMarkKey, itemID, domain.PSEMarkKey)
		return err
	}
	return nil
}

// Create は出品・項目を保存し、写真を結び付け、マッチングの job を積む。
func (r *ItemRepository) Create(ctx context.Context, it domain.Item, attrs []domain.Attribute, imageIDs []uint64) (domain.Item, error) {
	err := inTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			"INSERT INTO items (owner_id, category_id, name, `condition`, description, min_price, negotiation_style, shipping_method, shipping_payer, status, accept_offers, restriction_code, restriction_confirmed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			it.OwnerID, it.CategoryID, it.Name, string(it.Condition), nullString(it.Description), it.MinPrice, string(it.NegotiationStyle),
			string(orDefault(it.ShippingMethod, "undecided")), string(orDefault(it.ShippingPayer, domain.PayerSeller)), string(it.Status), it.AcceptOffers,
			nullString(string(it.RestrictionCode)), it.RestrictionConfirmedAt)
		if err != nil {
			return fmt.Errorf("insert item: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		it.ID = uint64(id)
		if err := insertAttributes(ctx, tx, it.ID, attrs); err != nil {
			return err
		}
		if err := syncPSERequest(ctx, tx, it.ID, attrs); err != nil {
			return err
		}
		for i, imgID := range imageIDs {
			res, err := tx.ExecContext(ctx,
				`UPDATE item_images SET item_id = ?, sort_order = ? WHERE id = ? AND owner_id = ? AND item_id IS NULL`,
				it.ID, i, imgID, it.OwnerID)
			if err != nil {
				return fmt.Errorf("attach image: %w", err)
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return domain.ErrConflict
			}
		}
		// 先に下調べをして、終わったらマッチングに進む（下調べの job が match_item を積む）。相手役の出品は後回し
		var demo bool
		if err := tx.QueryRowContext(ctx, `SELECT is_demo FROM users WHERE id = ?`, it.OwnerID).Scan(&demo); err != nil {
			return fmt.Errorf("owner: %w", err)
		}
		jt := domain.JobResearchItem
		if demo {
			jt = domain.JobResearchSeed
		}
		return enqueueJob(ctx, tx, string(jt), it.ID)
	})
	return it, err
}

// FindDetail は出品と項目・写真・進行中の交渉を返す。
func (r *ItemRepository) FindDetail(ctx context.Context, id uint64) (domain.ItemDetail, error) {
	it, err := scanItem(r.db.QueryRowContext(ctx, "SELECT "+itemColumns+" FROM items WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ItemDetail{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.ItemDetail{}, fmt.Errorf("find item: %w", err)
	}
	d := domain.ItemDetail{Item: it}

	rows, err := r.db.QueryContext(ctx, "SELECT `key`, value, verification_status, source FROM item_attributes WHERE item_id = ? ORDER BY id", id)
	if err != nil {
		return d, fmt.Errorf("find attributes: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var a domain.Attribute
		var v, src sql.NullString
		var status string
		if err := rows.Scan(&a.Key, &v, &status, &src); err != nil {
			return d, err
		}
		a.Status = domain.VerificationStatus(status)
		if v.Valid {
			a.Value = &v.String
		}
		if src.Valid {
			s := domain.AttributeSource(src.String)
			a.Source = &s
		}
		d.Attributes = append(d.Attributes, a)
	}
	if err := rows.Err(); err != nil {
		return d, err
	}

	if d.Images, err = r.images(ctx, []uint64{id}); err != nil {
		return d, err
	}

	var negID uint64
	err = r.db.QueryRowContext(ctx, `SELECT id FROM negotiations WHERE item_id = ? AND status IN ('running','agreed') ORDER BY id DESC LIMIT 1`, id).Scan(&negID)
	if err == nil {
		d.NegotiationID = &negID
	} else if !errors.Is(err, sql.ErrNoRows) {
		return d, fmt.Errorf("find negotiation: %w", err)
	}
	// 進行中の交渉のまとめ: 金額がまとまって購入を待っている人がいれば agreed、相談中だけなら running
	switch {
	case d.MatchedCount > 0:
		d.NegotiationStatus = domain.NegAgreed
	case d.NegotiatingCount > 0:
		d.NegotiationStatus = domain.NegRunning
	}

	// 出品者に見せてよい会話だけ（domain.Conversation.VisibleTo と同じ: 売れたあとか、購入者が1通でも送ったもの）
	var convID uint64
	err = r.db.QueryRowContext(ctx, `SELECT c.id FROM conversations c
		JOIN negotiations n ON n.id = c.negotiation_id
		LEFT JOIN orders o ON o.id = c.order_id
		WHERE n.item_id = ? AND `+activeConversation+`
		  AND (c.order_id IS NOT NULL OR EXISTS (SELECT 1 FROM messages mm WHERE mm.conversation_id = c.id))
		ORDER BY c.id DESC LIMIT 1`, id).Scan(&convID)
	if err == nil {
		d.ConversationID = &convID
	} else if !errors.Is(err, sql.ErrNoRows) {
		return d, fmt.Errorf("find conversation: %w", err)
	}
	return d, nil
}

// images は、出品に結び付いた写真を並び順で返す。
func (r *ItemRepository) images(ctx context.Context, itemIDs []uint64) ([]domain.ItemImage, error) {
	if len(itemIDs) == 0 {
		return nil, nil
	}
	args := make([]any, len(itemIDs))
	for i, id := range itemIDs {
		args[i] = id
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, item_id, owner_id, object_name, kind, sort_order, created_at, COALESCE(restriction_code, ''), COALESCE(restriction_certainty, '') FROM item_images
		 WHERE item_id IN (?`+strings.Repeat(",?", len(itemIDs)-1)+`) ORDER BY item_id, sort_order`, args...)
	if err != nil {
		return nil, fmt.Errorf("find images: %w", err)
	}
	defer rows.Close()
	var out []domain.ItemImage
	for rows.Next() {
		var img domain.ItemImage
		var itemID uint64
		var kind string
		if err := rows.Scan(&img.ID, &itemID, &img.OwnerID, &img.ObjectName, &kind, &img.SortOrder, &img.CreatedAt, &img.RestrictionCode, &img.RestrictionCertainty); err != nil {
			return nil, err
		}
		img.ItemID, img.Kind = &itemID, domain.ImageKind(kind)
		out = append(out, img)
	}
	return out, rows.Err()
}

// ListByOwner は、削除していない自分の出品を新しい順に返す。
func (r *ItemRepository) ListByOwner(ctx context.Context, ownerID uint64) ([]domain.ItemSummary, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT "+itemColumns+" FROM items WHERE owner_id = ? AND status <> 'deleted' ORDER BY created_at DESC, id DESC", ownerID)
	if err != nil {
		return nil, fmt.Errorf("list items: %w", err)
	}
	defer rows.Close()
	var out []domain.ItemSummary
	var ids []uint64
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, domain.ItemSummary{Item: it})
		ids = append(ids, it.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	imgs, err := r.images(ctx, ids)
	if err != nil {
		return nil, err
	}
	first := map[uint64]domain.ItemImage{}
	for _, img := range imgs {
		if _, ok := first[*img.ItemID]; !ok {
			first[*img.ItemID] = img
		}
	}
	for i := range out {
		if img, ok := first[out[i].ID]; ok {
			out[i].MainImage = &img
		}
	}
	return out, nil
}

// Update は version が一致するときだけ変える。
func (r *ItemRepository) Update(ctx context.Context, id uint64, version uint32, ch domain.ItemChanges, rematch bool) error {
	sets := []string{"version = version + 1"}
	var args []any
	add := func(col string, v any) {
		sets = append(sets, col+" = ?")
		args = append(args, v)
	}
	if ch.Name != nil {
		add("name", *ch.Name)
	}
	if ch.Condition != nil {
		add("`condition`", string(*ch.Condition))
	}
	if ch.Description != nil {
		add("description", nullString(*ch.Description))
	}
	if ch.MinPrice != nil {
		add("min_price", *ch.MinPrice)
	}
	if ch.NegotiationStyle != nil {
		add("negotiation_style", string(*ch.NegotiationStyle))
	}
	if ch.ShippingMethod != nil {
		add("shipping_method", string(*ch.ShippingMethod))
	}
	if ch.ShippingPayer != nil {
		add("shipping_payer", string(*ch.ShippingPayer))
	}
	if ch.AcceptOffers != nil {
		add("accept_offers", *ch.AcceptOffers)
	}
	if ch.Restriction != nil {
		add("restriction_code", nullString(string(ch.Restriction.Code)))
		add("restriction_confirmed_at", ch.Restriction.ConfirmedAt)
	}
	args = append(args, id, version)
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE items SET "+strings.Join(sets, ", ")+" WHERE id = ? AND version = ?", args...)
		if err != nil {
			return fmt.Errorf("update item: %w", err)
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return domain.ErrConflict
		}
		if ch.Attributes != nil {
			if _, err := tx.ExecContext(ctx, `DELETE FROM item_attributes WHERE item_id = ?`, id); err != nil {
				return fmt.Errorf("replace attributes: %w", err)
			}
			if err := insertAttributes(ctx, tx, id, *ch.Attributes); err != nil {
				return err
			}
			if err := syncPSERequest(ctx, tx, id, *ch.Attributes); err != nil {
				return err
			}
		}
		// 進行中の交渉を、変更に合わせて取り消す（組み合わせは閉じない。判定し直して、もう一度交渉できる）。
		// 金額がまとまっていた購入者には「まとまりませんでした。引き続き探しています」と知らせる（変えた理由は知らせない）
		suspend := endOptions{keepPair: true, buyerNotice: domain.NotifyFailed, agreedOnly: true, reason: domain.EndChanged, rematchIntents: true}
		switch {
		case ch.ChangesContent() || ch.StopsOffers():
			// 購入希望者が確かめる内容を変えた・売るのを止めた: すべて取り消す
			if _, err := endNegotiations(ctx, tx, "n.item_id = ?", []any{id}, suspend); err != nil {
				return err
			}
		default:
			if ch.MinPrice != nil {
				// 「これ以上なら売る」を上げた: まとまっていた金額が新しい下限に届かないものだけ取り消す（出品者が同意したのは「この金額以上」）。
				// 相談中のものは続ける（審判は、次の1手から新しい下限で確かめる）
				if _, err := endNegotiations(ctx, tx, "n.item_id = ? AND n.status = 'agreed' AND n.agreed_price < ?", []any{id, *ch.MinPrice}, suspend); err != nil {
					return err
				}
			}
			if ch.ShippingPayer != nil {
				// 送料の負担を変えた: まとまっていたものは、同じ金額でも購入者の負担が変わるので取り消す（12/8）。
				// 相談中のものは続ける（購入のときは、その時点の送料の負担で取引になる）
				if _, err := endNegotiations(ctx, tx, "n.item_id = ? AND n.status = 'agreed'", []any{id}, suspend); err != nil {
					return err
				}
			}
		}
		if ch.AffectsMatching() && !ch.OnlyAcceptOffers() {
			if err := forgetJudgements(ctx, tx, "item_id", id); err != nil {
				return err
			}
		}
		// 商品名・項目・説明が変わったら、下調べからやり直す
		if ch.Name != nil || ch.Attributes != nil || ch.Description != nil {
			if _, err := tx.ExecContext(ctx, `UPDATE items SET knowledge = NULL, knowledge_at = NULL WHERE id = ?`, id); err != nil {
				return fmt.Errorf("reset knowledge: %w", err)
			}
			if rematch {
				return enqueueJob(ctx, tx, string(domain.JobResearchItem), id)
			}
		}
		if rematch {
			return enqueueJob(ctx, tx, "match_item", id)
		}
		return nil
	})
}

// SetKnowledge は下調べを保存する（空なら「調べたが特定できなかった」）。
func (r *ItemRepository) SetKnowledge(ctx context.Context, itemID uint64, text string) error {
	if _, err := r.db.ExecContext(ctx, `UPDATE items SET knowledge = ?, knowledge_at = UTC_TIMESTAMP(3) WHERE id = ?`, nullString(text), itemID); err != nil {
		return fmt.Errorf("set knowledge: %w", err)
	}
	return nil
}

// CachedKnowledge は、同じカテゴリ・同じ商品名で since 以降に調べた要約。
func (r *ItemRepository) CachedKnowledge(ctx context.Context, categoryID uint32, name string, since time.Time) (string, bool, error) {
	var text sql.NullString
	err := r.db.QueryRowContext(ctx, `SELECT knowledge FROM items WHERE category_id = ? AND name = ? AND knowledge_at >= ?
		ORDER BY knowledge_at DESC LIMIT 1`, categoryID, name, since.UTC()).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("cached knowledge: %w", err)
	}
	return text.String, true, nil
}

// Delete は削除済みにし、進行中の交渉をすべて取り消す（相手に知らせ、相手の探しものには、空いた枠でほかの候補を探す job を積む）。
func (r *ItemRepository) Delete(ctx context.Context, id uint64) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		var status string
		if err := tx.QueryRowContext(ctx, `SELECT status FROM items WHERE id = ? FOR UPDATE`, id).Scan(&status); err != nil {
			return fmt.Errorf("lock item: %w", err)
		}
		if status == string(domain.ItemSold) {
			return domain.ErrConflict
		}
		if _, err := tx.ExecContext(ctx, `UPDATE items SET status = 'deleted', accept_offers = FALSE, version = version + 1 WHERE id = ?`, id); err != nil {
			return fmt.Errorf("delete item: %w", err)
		}
		// 進行中の交渉をすべて取り消し、相手（探しもの）に知らせて、空いた枠でほかの候補を探させる
		_, err := endNegotiations(ctx, tx, "n.item_id = ?", []any{id},
			endOptions{buyerNotice: domain.NotifyFailed, reason: domain.EndChanged, rematchIntents: true})
		return err
	})
}

// CountCreatedSince は、since 以降に出品した数。
func (r *ItemRepository) CountCreatedSince(ctx context.Context, ownerID uint64, since time.Time) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM items WHERE owner_id = ? AND created_at >= ?`, ownerID, since.UTC()).Scan(&n)
	return n, err
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// orDefault は、空なら def を返す。
func orDefault[T ~string](v, def T) T {
	if v == "" {
		return def
	}
	return v
}

// AddImages は、募集中の出品に写真を足す（金額を相談中の相手がいてもよい）。attrs があれば、項目を置きかえる
// （相談中の相手がいなければ探し直す。いれば、交渉に進まなかった判定だけを消す）。
func (r *ItemRepository) AddImages(ctx context.Context, itemID, ownerID uint64, imageIDs []uint64, attrs *[]domain.Attribute, confirmed []string) error {
	// ほかの処理とロックの順が食い違ってデッドロックで取り消されたときは、1回だけやり直す
	err := r.addImages(ctx, itemID, ownerID, imageIDs, attrs, confirmed)
	if isDeadlock(err) {
		err = r.addImages(ctx, itemID, ownerID, imageIDs, attrs, confirmed)
	}
	return err
}

func (r *ItemRepository) addImages(ctx context.Context, itemID, ownerID uint64, imageIDs []uint64, attrs *[]domain.Attribute, confirmed []string) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		// 行のロックは 出品 → 交渉 の順で取る（交渉の開始・購入と同じ順）。
		// 進行中の交渉をロックしておくので、この間に「まとまった」に変わることはない（交渉の1手の記録は、この前かあとになる）
		var status string
		if err := tx.QueryRowContext(ctx, `SELECT status FROM items WHERE id = ? AND owner_id = ? FOR UPDATE`, itemID, ownerID).Scan(&status); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("lock item: %w", err)
		}
		rows, err := tx.QueryContext(ctx, `SELECT match_id, status FROM negotiations WHERE item_id = ? AND status IN ('running','agreed') ORDER BY id FOR UPDATE`, itemID)
		if err != nil {
			return fmt.Errorf("lock negotiations: %w", err)
		}
		var matchIDs []uint64
		matched := 0
		for rows.Next() {
			var matchID uint64
			var negStatus string
			if err := rows.Scan(&matchID, &negStatus); err != nil {
				rows.Close()
				return err
			}
			matchIDs = append(matchIDs, matchID)
			if negStatus == string(domain.NegAgreed) {
				matched++
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if err := domain.CanAddPhotos(domain.ItemStatus(status), matched); err != nil {
			return err
		}
		var count, next int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(MAX(sort_order) + 1, 0) FROM item_images WHERE item_id = ?`, itemID).Scan(&count, &next); err != nil {
			return fmt.Errorf("count images: %w", err)
		}
		if count+len(imageIDs) > domain.MaxItemImageCount {
			return domain.ErrTooManyImages
		}
		for i, imgID := range imageIDs {
			res, err := tx.ExecContext(ctx, `UPDATE item_images SET item_id = ?, sort_order = ? WHERE id = ? AND owner_id = ? AND item_id IS NULL`,
				itemID, next+i, imgID, ownerID)
			if err != nil {
				return fmt.Errorf("attach image: %w", err)
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return domain.ErrConflict
			}
		}
		if attrs == nil {
			_, err := tx.ExecContext(ctx, `UPDATE items SET version = version + 1 WHERE id = ?`, itemID)
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM item_attributes WHERE item_id = ?`, itemID); err != nil {
			return fmt.Errorf("replace attributes: %w", err)
		}
		if err := insertAttributes(ctx, tx, itemID, *attrs); err != nil {
			return err
		}
		if err := syncPSERequest(ctx, tx, itemID, *attrs); err != nil {
			return err
		}
		// 交渉に進まなかった組み合わせの判定は消す。写真を足す前に「不一致」とされた相手が、もう一度判定されるように
		// （進行中の交渉とその判定は、交渉があるので残る）
		if err := forgetJudgements(ctx, tx, "item_id", itemID); err != nil {
			return err
		}
		if len(matchIDs) > 0 {
			// 相談中の相手がいる: 探し直しはしない（仕事を積まない）。交渉係は次の1手で、新しい項目を読み直す。
			// 進行中の交渉の「確かめられなかった項目」（購入の確認の画面に出る）から、確認済みになったものを外す
			for _, matchID := range matchIDs {
				var raw []byte
				if err := tx.QueryRowContext(ctx, `SELECT unconfirmed_keys FROM matches WHERE id = ?`, matchID).Scan(&raw); err != nil {
					return fmt.Errorf("read match: %w", err)
				}
				var unconfirmed []string
				_ = json.Unmarshal(raw, &unconfirmed)
				left, err := json.Marshal(domain.RemoveConfirmed(unconfirmed, confirmed))
				if err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `UPDATE matches SET unconfirmed_keys = ? WHERE id = ?`, left, matchID); err != nil {
					return fmt.Errorf("refresh unconfirmed keys: %w", err)
				}
			}
			_, err = tx.ExecContext(ctx, `UPDATE items SET version = version + 1 WHERE id = ?`, itemID)
			return err
		}
		// 相談中の相手がいない: PATCH で項目を変えたときと同じように、下調べからやり直す
		if _, err := tx.ExecContext(ctx, `UPDATE items SET version = version + 1, knowledge = NULL, knowledge_at = NULL WHERE id = ?`, itemID); err != nil {
			return fmt.Errorf("reset knowledge: %w", err)
		}
		return enqueueJob(ctx, tx, string(domain.JobResearchItem), itemID)
	})
}
