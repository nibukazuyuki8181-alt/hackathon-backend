package domain

import (
	"context"
	"time"
)

// OrderStatus は取引の状態。
type OrderStatus string

const (
	OrderAwaitingShipment OrderStatus = "awaiting_shipment"
	OrderShipped          OrderStatus = "shipped"
)

// Order は成立した取引（双方の承認で作られる。決済はしない）。
type Order struct {
	ID             uint64
	ItemID         uint64
	BuyerID        uint64
	SellerID       uint64
	Price          uint32
	NegotiationID  uint64
	Status         OrderStatus
	CreatedAt      time.Time
	ShippedAt      *time.Time
	ConversationID uint64
	ItemName       string
	ItemImage      string // 先頭の写真のオブジェクト名
}

// ApproveResult は承認のあとの状態。
type ApproveResult struct {
	Completed bool   // 双方の承認がそろって取引が成立した
	OrderID   uint64 // 成立したときの取引
}

// ReviewRepository は、まとまった交渉の確認（承認・見送り・期限切れ）と取引の読み書き。
type ReviewRepository interface {
	// Approve は side の承認を記録する。両方そろったら、出品の行をロックして取引と会話を作り、
	// 出品を売却済み・探しものを見つかった・交渉を completed にする（同じ商品は二重に売れない）。
	// 交渉が agreed でなければ ErrConflict。
	Approve(ctx context.Context, negotiationID uint64, side Side) (ApproveResult, error)
	// Decline は見送り。agreed のときだけ declined にして、両方を募集中に戻す。
	Decline(ctx context.Context, negotiationID uint64) error
	// Expire は、期限を過ぎた agreed の交渉を expired にして、両方を募集中に戻す。期限前なら何もしない（ok=false）。
	Expire(ctx context.Context, negotiationID uint64, now time.Time) (ok bool, err error)
	// Approvals は、購入者・出品者の承認の有無と、一致の判定で確かめられなかった項目。
	Approvals(ctx context.Context, negotiationID uint64) (buyer, seller bool, unconfirmed []string, err error)
	ListOrders(ctx context.Context, userID uint64) ([]Order, error)
	// Ship は出品者が「発送した」にする。出品者本人で発送待ちのときだけ。
	Ship(ctx context.Context, orderID, sellerID uint64) error
}
