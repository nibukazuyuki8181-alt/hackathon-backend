package mysql

import (
	"context"
	"database/sql"
	"fmt"
)

// LikeRepository は domain.LikeRepository の MySQL 実装。
type LikeRepository struct {
	db *sql.DB
}

// NewLikeRepository を作る。
func NewLikeRepository(db *sql.DB) *LikeRepository { return &LikeRepository{db: db} }

// CanLike は、その人が購入者として交渉したことのある商品か（状態は問わない。取り消されたあとでも、外せるように）。
func (r *LikeRepository) CanLike(ctx context.Context, userID, itemID uint64) (bool, error) {
	var ok bool
	if err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM negotiations WHERE buyer_id = ? AND item_id = ?)`, userID, itemID).Scan(&ok); err != nil {
		return false, fmt.Errorf("can like: %w", err)
	}
	return ok, nil
}

// Like は、いいねを付ける。2回押しても1行のまま（最初に押した日時を残す）。
func (r *LikeRepository) Like(ctx context.Context, userID, itemID uint64) error {
	if _, err := r.db.ExecContext(ctx, `INSERT IGNORE INTO item_likes (user_id, item_id) VALUES (?, ?)`, userID, itemID); err != nil {
		return fmt.Errorf("like: %w", err)
	}
	return nil
}

// Unlike は、いいねを外す。
func (r *LikeRepository) Unlike(ctx context.Context, userID, itemID uint64) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM item_likes WHERE user_id = ? AND item_id = ?`, userID, itemID); err != nil {
		return fmt.Errorf("unlike: %w", err)
	}
	return nil
}

// Liked は、その人がその商品にいいねを付けているか。
func (r *LikeRepository) Liked(ctx context.Context, userID, itemID uint64) (bool, error) {
	var ok bool
	if err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM item_likes WHERE user_id = ? AND item_id = ?)`, userID, itemID).Scan(&ok); err != nil {
		return false, fmt.Errorf("liked: %w", err)
	}
	return ok, nil
}
