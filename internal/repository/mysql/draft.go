package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// DraftRepository は domain.DraftRepository と domain.TodoRepository の MySQL 実装。
type DraftRepository struct {
	db *sql.DB
}

// NewDraftRepository を作る。
func NewDraftRepository(db *sql.DB) *DraftRepository { return &DraftRepository{db: db} }

func scanDraft(row interface{ Scan(...any) error }) (domain.Draft, error) {
	var d domain.Draft
	var data []byte
	err := row.Scan(&d.ID, &d.OwnerID, &data, &d.UpdatedAt)
	d.Data = data
	return d, err
}

// Create は下書きを保存する。
func (r *DraftRepository) Create(ctx context.Context, ownerID uint64, data []byte) (domain.Draft, error) {
	res, err := r.db.ExecContext(ctx, `INSERT INTO item_drafts (owner_id, data) VALUES (?, ?)`, ownerID, data)
	if err != nil {
		return domain.Draft{}, fmt.Errorf("create draft: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.Draft{}, err
	}
	return r.Find(ctx, uint64(id), ownerID)
}

// Update は下書きを書き換える。
func (r *DraftRepository) Update(ctx context.Context, id, ownerID uint64, data []byte) (domain.Draft, error) {
	if _, err := r.Find(ctx, id, ownerID); err != nil {
		return domain.Draft{}, err
	}
	if _, err := r.db.ExecContext(ctx, `UPDATE item_drafts SET data = ?, updated_at = UTC_TIMESTAMP(3) WHERE id = ? AND owner_id = ?`, data, id, ownerID); err != nil {
		return domain.Draft{}, fmt.Errorf("update draft: %w", err)
	}
	return r.Find(ctx, id, ownerID)
}

// Find は本人の下書きを返す。
func (r *DraftRepository) Find(ctx context.Context, id, ownerID uint64) (domain.Draft, error) {
	d, err := scanDraft(r.db.QueryRowContext(ctx, `SELECT id, owner_id, data, updated_at FROM item_drafts WHERE id = ? AND owner_id = ?`, id, ownerID))
	if errors.Is(err, sql.ErrNoRows) {
		return d, domain.ErrNotFound
	}
	if err != nil {
		return d, fmt.Errorf("find draft: %w", err)
	}
	return d, nil
}

// ListByOwner は下書きを新しい順に返す。
func (r *DraftRepository) ListByOwner(ctx context.Context, ownerID uint64) ([]domain.Draft, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, owner_id, data, updated_at FROM item_drafts WHERE owner_id = ? ORDER BY updated_at DESC, id DESC`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("list drafts: %w", err)
	}
	defer rows.Close()
	var out []domain.Draft
	for rows.Next() {
		d, err := scanDraft(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Delete は下書きを消す（写真は残る。出品に使われなかった写真の掃除は別の課題）。
func (r *DraftRepository) Delete(ctx context.Context, id, ownerID uint64) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM item_drafts WHERE id = ? AND owner_id = ?`, id, ownerID)
	if err != nil {
		return fmt.Errorf("delete draft: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// Todos は、やることリスト（承認待ち・発送待ち・評価・下書き）を新しい順に返す。
func (r *DraftRepository) Todos(ctx context.Context, userID uint64) ([]domain.Todo, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT 'approve', n.id, i.name, n.expires_at, n.last_activity_at
		  FROM negotiations n JOIN items i ON i.id = n.item_id
		 WHERE n.status = 'agreed'
		   AND ((n.buyer_id = ? AND n.buyer_approved_at IS NULL) OR (n.seller_id = ? AND n.seller_approved_at IS NULL))
		UNION ALL
		SELECT 'ship', o.id, i.name, NULL, o.created_at
		  FROM orders o JOIN items i ON i.id = o.item_id
		 WHERE o.seller_id = ? AND o.status = 'awaiting_shipment'
		UNION ALL
		SELECT 'rate', o.id, i.name, NULL, o.created_at
		  FROM orders o JOIN items i ON i.id = o.item_id
		 WHERE (o.buyer_id = ? OR o.seller_id = ?) AND o.status = 'delivered'
		   AND NOT EXISTS (SELECT 1 FROM ratings rt WHERE rt.order_id = o.id AND rt.rater_id = ?)
		UNION ALL
		SELECT 'cancel', o.id, i.name, NULL, o.cancel_requested_at
		  FROM orders o JOIN items i ON i.id = o.item_id
		 WHERE o.status IN ('awaiting_shipment','shipped')
		   AND ((o.buyer_id = ? AND o.cancel_requested_by = 'seller') OR (o.seller_id = ? AND o.cancel_requested_by = 'buyer'))
		UNION ALL
		SELECT 'draft', d.id, COALESCE(JSON_UNQUOTE(JSON_EXTRACT(d.data, '$.name')), ''), NULL, d.updated_at
		  FROM item_drafts d
		 WHERE d.owner_id = ?
		ORDER BY 5 DESC`, userID, userID, userID, userID, userID, userID, userID, userID, userID)
	if err != nil {
		return nil, fmt.Errorf("list todos: %w", err)
	}
	defer rows.Close()
	var out []domain.Todo
	for rows.Next() {
		var t domain.Todo
		var kind string
		var deadline sql.NullTime
		if err := rows.Scan(&kind, &t.RefID, &t.Title, &deadline, &t.At); err != nil {
			return nil, err
		}
		t.Kind = domain.TodoKind(kind)
		if deadline.Valid {
			d := deadline.Time
			t.Deadline = &d
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
