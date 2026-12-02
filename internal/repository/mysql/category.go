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

// List はカテゴリを登録順に返す。
func (r *CategoryRepository) List(ctx context.Context) ([]domain.Category, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, name, attribute_keys, prompt_label_photo FROM categories ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	defer rows.Close()
	var out []domain.Category
	for rows.Next() {
		var c domain.Category
		var keys []byte
		if err := rows.Scan(&c.ID, &c.Name, &keys, &c.PromptLabelPhoto); err != nil {
			return nil, fmt.Errorf("scan category: %w", err)
		}
		if err := json.Unmarshal(keys, &c.AttributeKeys); err != nil {
			return nil, fmt.Errorf("category keys: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
