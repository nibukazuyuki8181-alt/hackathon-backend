package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// EmbeddingRepository は domain.EmbeddingRepository の MySQL 実装（embeddings テーブル）。
type EmbeddingRepository struct{ db *sql.DB }

// NewEmbeddingRepository を作る。
func NewEmbeddingRepository(db *sql.DB) *EmbeddingRepository { return &EmbeddingRepository{db: db} }

// Find は、ids のうち保存してあるベクトルを返す。
func (r *EmbeddingRepository) Find(ctx context.Context, kind domain.EmbedKind, ids []uint64) (map[uint64]domain.Embedding, error) {
	out := map[uint64]domain.Embedding{}
	for start := 0; start < len(ids); start += 500 {
		end := min(start+500, len(ids))
		parts := make([]string, 0, end-start)
		for _, id := range ids[start:end] {
			parts = append(parts, strconv.FormatUint(id, 10))
		}
		rows, err := r.db.QueryContext(ctx, `SELECT ref_id, text_hash, vector FROM embeddings WHERE kind = ? AND ref_id IN (`+strings.Join(parts, ", ")+`)`, string(kind))
		if err != nil {
			return nil, fmt.Errorf("find embeddings: %w", err)
		}
		for rows.Next() {
			var e domain.Embedding
			var vec []byte
			if err := rows.Scan(&e.RefID, &e.Hash, &vec); err != nil {
				rows.Close()
				return nil, err
			}
			e.Vector = domain.DecodeVector(vec)
			out[e.RefID] = e
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Save は、ベクトルを保存する（あれば書きかえる）。
func (r *EmbeddingRepository) Save(ctx context.Context, kind domain.EmbedKind, e domain.Embedding) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO embeddings (kind, ref_id, text_hash, dims, vector) VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE text_hash = VALUES(text_hash), dims = VALUES(dims), vector = VALUES(vector)`,
		string(kind), e.RefID, e.Hash, len(e.Vector), domain.EncodeVector(e.Vector))
	if err != nil {
		return fmt.Errorf("save embedding: %w", err)
	}
	return nil
}

// Missing は、募集中の出品（kind=item）・探しもの（kind=intent）のうち、ベクトルがまだないものを、古い順に最大 limit 件。
func (r *EmbeddingRepository) Missing(ctx context.Context, kind domain.EmbedKind, limit int) ([]uint64, error) {
	q := `SELECT i.id FROM items i LEFT JOIN embeddings e ON e.kind = 'item' AND e.ref_id = i.id
		WHERE i.status = 'active' AND e.ref_id IS NULL ORDER BY i.id LIMIT ?`
	if kind == domain.EmbedIntent {
		q = `SELECT pi.id FROM purchase_intents pi LEFT JOIN embeddings e ON e.kind = 'intent' AND e.ref_id = pi.id
		WHERE pi.status = 'active' AND e.ref_id IS NULL ORDER BY pi.id LIMIT ?`
	}
	rows, err := r.db.QueryContext(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("missing embeddings: %w", err)
	}
	defer rows.Close()
	var out []uint64
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
