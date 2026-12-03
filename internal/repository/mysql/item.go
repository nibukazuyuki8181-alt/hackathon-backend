package mysql

import (
	"context"
	"database/sql"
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

const itemColumns = "id, owner_id, category_id, name, `condition`, description, knowledge, min_price, negotiation_style, shipping_method, shipping_payer, status, accept_offers, version, created_at, updated_at"

func scanItem(row interface{ Scan(...any) error }) (domain.Item, error) {
	var it domain.Item
	var cond, style, status, ship, payer string
	var desc, knowledge sql.NullString
	var minPrice sql.NullInt64
	err := row.Scan(&it.ID, &it.OwnerID, &it.CategoryID, &it.Name, &cond, &desc, &knowledge, &minPrice, &style, &ship, &payer, &status, &it.AcceptOffers, &it.Version, &it.CreatedAt, &it.UpdatedAt)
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

// Create は出品・項目を保存し、写真を結び付け、マッチングの job を積む。
func (r *ItemRepository) Create(ctx context.Context, it domain.Item, attrs []domain.Attribute, imageIDs []uint64) (domain.Item, error) {
	err := inTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			"INSERT INTO items (owner_id, category_id, name, `condition`, description, min_price, negotiation_style, shipping_method, shipping_payer, status, accept_offers) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			it.OwnerID, it.CategoryID, it.Name, string(it.Condition), nullString(it.Description), it.MinPrice, string(it.NegotiationStyle),
			string(orDefault(it.ShippingMethod, "undecided")), string(orDefault(it.ShippingPayer, domain.PayerSeller)), string(it.Status), it.AcceptOffers)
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
		`SELECT id, item_id, owner_id, object_name, kind, sort_order, created_at FROM item_images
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
		if err := rows.Scan(&img.ID, &itemID, &img.OwnerID, &img.ObjectName, &kind, &img.SortOrder, &img.CreatedAt); err != nil {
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
	} else if ch.ClearMinPrice {
		add("min_price", nil)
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

// Delete は削除済みにし、進行中の交渉を取り消して、相手の探しものを募集中に戻す。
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
		// 進行中の交渉の相手（探しもの）を募集中に戻し、組み合わせを閉じ、交渉を取り消す
		if _, err := tx.ExecContext(ctx, `
			UPDATE purchase_intents pi
			JOIN matches m ON m.purchase_intent_id = pi.id
			JOIN negotiations n ON n.match_id = m.id
			SET pi.status = 'active'
			WHERE n.item_id = ? AND n.status IN ('running','agreed') AND pi.status = 'negotiating'`, id); err != nil {
			return fmt.Errorf("release intents: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE matches m JOIN negotiations n ON n.match_id = m.id
			SET m.status = 'closed'
			WHERE n.item_id = ? AND n.status IN ('running','agreed')`, id); err != nil {
			return fmt.Errorf("close matches: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE negotiations SET status = 'cancelled' WHERE item_id = ? AND status IN ('running','agreed')`, id); err != nil {
			return fmt.Errorf("cancel negotiations: %w", err)
		}
		return nil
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
