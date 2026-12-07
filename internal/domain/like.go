package domain

import "context"

// LikeRepository は、候補の商品への「いいね」（12/7）。押した本人にだけ見せ、出品者には見せない（数も出さない）。
type LikeRepository interface {
	// CanLike は、その人が購入者として交渉したことのある商品か（探すタブの候補として見えた商品だけ、いいねできる）。
	CanLike(ctx context.Context, userID, itemID uint64) (bool, error)
	// Like は、いいねを付ける（付いていれば何もしない）。
	Like(ctx context.Context, userID, itemID uint64) error
	// Unlike は、いいねを外す（付いていなければ何もしない）。
	Unlike(ctx context.Context, userID, itemID uint64) error
	// Liked は、その人がその商品にいいねを付けているか。
	Liked(ctx context.Context, userID, itemID uint64) (bool, error)
}
