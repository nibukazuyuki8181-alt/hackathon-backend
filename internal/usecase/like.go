package usecase

import (
	"context"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// LikeUsecase は、候補の商品への「いいね」（12/7）。押した本人にだけ見せる（出品者には見せない。数も出さない）。
type LikeUsecase struct {
	likes domain.LikeRepository
}

// NewLikeUsecase を作る。
func NewLikeUsecase(likes domain.LikeRepository) *LikeUsecase { return &LikeUsecase{likes: likes} }

// Like は、いいねを付ける（何度押しても同じ）。いいねできるのは、購入者として交渉したことのある商品（探すタブの候補）だけ。
// ほかの商品は、あるかどうかも分からないように「見つかりません」にする。
func (u *LikeUsecase) Like(ctx context.Context, user domain.User, itemID uint64) error {
	ok, err := u.likes.CanLike(ctx, user.ID, itemID)
	if err != nil {
		return err
	}
	if !ok {
		return errItemNotFound
	}
	return u.likes.Like(ctx, user.ID, itemID)
}

// Unlike は、いいねを外す（付いていなくてもよい。自分の行を消すだけなので、商品は確かめない）。
func (u *LikeUsecase) Unlike(ctx context.Context, user domain.User, itemID uint64) error {
	return u.likes.Unlike(ctx, user.ID, itemID)
}

// Liked は、その人がその商品にいいねを付けているか。
func (u *LikeUsecase) Liked(ctx context.Context, user domain.User, itemID uint64) (bool, error) {
	return u.likes.Liked(ctx, user.ID, itemID)
}
