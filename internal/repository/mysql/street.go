package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// StreetRepository は domain.StreetRepository の MySQL 実装。
type StreetRepository struct {
	db *sql.DB
}

// NewStreetRepository を作る。
func NewStreetRepository(db *sql.DB) *StreetRepository { return &StreetRepository{db: db} }

// Events は「街のようす」の出来事を新しい順に返す。
func (r *StreetRepository) Events(ctx context.Context, since time.Time, limit int) ([]domain.StreetEvent, error) {
	s := since.UTC()
	rows, err := r.db.QueryContext(ctx, `
		SELECT 'item_listed', i.category_id, i.created_at FROM items i JOIN users u ON u.id = i.owner_id
		 WHERE i.created_at >= ? AND i.status <> 'deleted' AND u.is_demo = FALSE
		UNION ALL
		SELECT 'intent_listed', p.category_id, p.created_at FROM purchase_intents p JOIN users u ON u.id = p.user_id
		 WHERE p.created_at >= ? AND p.status <> 'deleted' AND u.is_demo = FALSE
		UNION ALL
		SELECT 'met', i.category_id, n.created_at FROM negotiations n JOIN items i ON i.id = n.item_id
		 WHERE n.created_at >= ?
		UNION ALL
		SELECT 'agreed', i.category_id, n.last_activity_at FROM negotiations n JOIN items i ON i.id = n.item_id
		 WHERE n.status = 'agreed' AND n.last_activity_at >= ?
		UNION ALL
		SELECT 'completed', i.category_id, o.created_at FROM orders o JOIN items i ON i.id = o.item_id
		 WHERE o.created_at >= ?
		UNION ALL
		SELECT 'failed', i.category_id, n.last_activity_at FROM negotiations n JOIN items i ON i.id = n.item_id
		 WHERE n.status IN ('failed','declined','expired') AND n.last_activity_at >= ?
		ORDER BY 3 DESC
		LIMIT ?`, s, s, s, s, s, s, limit)
	if err != nil {
		return nil, fmt.Errorf("street events: %w", err)
	}
	defer rows.Close()
	var out []domain.StreetEvent
	for rows.Next() {
		var e domain.StreetEvent
		var kind string
		if err := rows.Scan(&kind, &e.CategoryID, &e.At); err != nil {
			return nil, err
		}
		e.Kind = domain.StreetEventKind(kind)
		out = append(out, e)
	}
	return out, rows.Err()
}

// DemandByCategory は、募集中の探しものの数を分類ごとに数える。
func (r *StreetRepository) DemandByCategory(ctx context.Context) (map[uint32]int, error) {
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
