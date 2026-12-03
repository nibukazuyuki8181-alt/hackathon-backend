package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// CategoryRepository は domain.CategoryRepository の MySQL 実装。
type CategoryRepository struct {
	db *sql.DB
}

// NewCategoryRepository を作る。
func NewCategoryRepository(db *sql.DB) *CategoryRepository { return &CategoryRepository{db: db} }

// List は、カテゴリの木を上から順に返す（同じ段は sort_order 順）。
// 項目は上の分類から引き継ぐ（型番ラベルの撮影を促すかは、各段の行にそのまま入っている）。
func (r *CategoryRepository) List(ctx context.Context) ([]domain.Category, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, parent_id, name, attribute_keys, prompt_label_photo FROM categories ORDER BY sort_order, id`)
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	defer rows.Close()
	var all []domain.Category
	for rows.Next() {
		var c domain.Category
		var parent sql.NullInt64
		var keys []byte
		if err := rows.Scan(&c.ID, &parent, &c.Label, &keys, &c.PromptLabelPhoto); err != nil {
			return nil, fmt.Errorf("scan category: %w", err)
		}
		if parent.Valid {
			p := uint32(parent.Int64)
			c.ParentID = &p
		}
		if err := json.Unmarshal(keys, &c.AttributeKeys); err != nil {
			return nil, fmt.Errorf("category keys: %w", err)
		}
		all = append(all, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return buildTree(all), nil
}

// buildTree は、親から順にたどって Path・Name・項目の引き継ぎ・Leaf を埋め、上から順（深さ優先）に並べる。
func buildTree(all []domain.Category) []domain.Category {
	children := map[uint32][]domain.Category{}
	var roots []domain.Category
	for _, c := range all {
		if c.ParentID == nil {
			roots = append(roots, c)
		} else {
			children[*c.ParentID] = append(children[*c.ParentID], c)
		}
	}
	var out []domain.Category
	var walk func(cs []domain.Category, parent *domain.Category)
	walk = func(cs []domain.Category, parent *domain.Category) {
		for _, c := range cs {
			keys := []string{}
			if parent != nil {
				c.Path = append(append([]string{}, parent.Path...), c.Label)
				keys = append(keys, parent.AttributeKeys...)
			} else {
				c.Path = []string{c.Label}
			}
			for _, k := range c.AttributeKeys {
				if !contains(keys, k) {
					keys = append(keys, k)
				}
			}
			c.AttributeKeys = keys
			c.Name = domain.JoinCategoryPath(c.Path)
			c.Leaf = len(children[c.ID]) == 0
			out = append(out, c)
			walk(children[c.ID], &c)
		}
	}
	walk(roots, nil)
	return out
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}
