package mysql

import (
	"context"
	"database/sql"
	"fmt"
)

// DemandRepository は domain.DemandRepository の MySQL 実装。
type DemandRepository struct {
	db *sql.DB
}

// NewDemandRepository を作る。
func NewDemandRepository(db *sql.DB) *DemandRepository { return &DemandRepository{db: db} }

// DemandByCategory は、募集中の探しものの数を分類ごとに数える。
func (r *DemandRepository) DemandByCategory(ctx context.Context) (map[uint32]int, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT category_id, COUNT(*) FROM purchase_intents WHERE status = 'active' GROUP BY category_id`)
	if err != nil {
		return nil, fmt.Errorf("demand: %w", err)
	}
	defer rows.Close()
	out := map[uint32]int{}
	for rows.Next() {
		var id uint32
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}
