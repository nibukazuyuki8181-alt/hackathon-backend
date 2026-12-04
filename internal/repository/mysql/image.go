package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// ItemImageRepository は domain.ItemImageRepository の MySQL 実装。
type ItemImageRepository struct {
	db *sql.DB
}

// NewItemImageRepository を作る。
func NewItemImageRepository(db *sql.DB) *ItemImageRepository { return &ItemImageRepository{db: db} }

// Create は item_images に1行足す。
func (r *ItemImageRepository) Create(ctx context.Context, img domain.ItemImage) (domain.ItemImage, error) {
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO item_images (item_id, owner_id, object_name, kind, sort_order) VALUES (?, ?, ?, ?, ?)`,
		img.ItemID, img.OwnerID, img.ObjectName, string(img.Kind), img.SortOrder)
	if err != nil {
		return domain.ItemImage{}, fmt.Errorf("create image: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.ItemImage{}, err
	}
	img.ID = uint64(id)
	return img, nil
}

// FindOwned は、ownerID の人の写真を ids の順で返す。
func (r *ItemImageRepository) FindOwned(ctx context.Context, ownerID uint64, ids []uint64) ([]domain.ItemImage, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := []any{ownerID}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, item_id, owner_id, object_name, kind, sort_order, created_at, COALESCE(restriction_code, ''), COALESCE(restriction_certainty, '') FROM item_images
		 WHERE owner_id = ? AND id IN (?`+strings.Repeat(",?", len(ids)-1)+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("find images: %w", err)
	}
	defer rows.Close()
	byID := map[uint64]domain.ItemImage{}
	for rows.Next() {
		var img domain.ItemImage
		var itemID sql.NullInt64
		var kind string
		if err := rows.Scan(&img.ID, &itemID, &img.OwnerID, &img.ObjectName, &kind, &img.SortOrder, &img.CreatedAt, &img.RestrictionCode, &img.RestrictionCertainty); err != nil {
			return nil, fmt.Errorf("scan image: %w", err)
		}
		if itemID.Valid {
			v := uint64(itemID.Int64)
			img.ItemID = &v
		}
		img.Kind = domain.ImageKind(kind)
		byID[img.ID] = img
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]domain.ItemImage, 0, len(ids))
	for _, id := range ids {
		img, ok := byID[id]
		if !ok {
			return nil, domain.ErrNotFound
		}
		out = append(out, img)
	}
	return out, nil
}

// SetRestriction は、写真の読み取りのときの AI の判定を、読み取った写真に残す。
func (r *ItemImageRepository) SetRestriction(ctx context.Context, ownerID uint64, ids []uint64, code, certainty string) error {
	if len(ids) == 0 {
		return nil
	}
	args := []any{nullString(code), nullString(certainty), ownerID}
	for _, id := range ids {
		args = append(args, id)
	}
	if _, err := r.db.ExecContext(ctx, `UPDATE item_images SET restriction_code = ?, restriction_certainty = ?
		WHERE owner_id = ? AND id IN (?`+strings.Repeat(",?", len(ids)-1)+`)`, args...); err != nil {
		return fmt.Errorf("set image restriction: %w", err)
	}
	return nil
}
