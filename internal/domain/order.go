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
	OrderDelivered        OrderStatus = "delivered" // 購入者が受け取った
	OrderCancelled        OrderStatus = "cancelled" // キャンセルの申請に相手が同意した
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
	MyStars        *uint8 // 見ている人がこの取引の相手に付けた評価（まだなら nil）

	Fee, Profit       uint32         // 販売手数料と販売利益（送料を引く前）。出品者にだけ見せる
	ShippingMethod    ShippingMethod // 配送方法
	ShippingPayer     ShippingPayer  // 送料の負担
	PaymentLabel      string         // 購入者の支払い方法（購入が確定したときのもの）
	ShipTo            *Address       // 発送先（購入が確定したときの購入者の住所）
	DeliveredAt       *time.Time
	CancelRequestedBy *Side
	CancelReason      string
	CancelRequestedAt *time.Time
	CancelledAt       *time.Time
}

const (
	// MaxRatingComment は、評価のひとことの最大の文字数。
	MaxRatingComment = 200
)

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
	// Rate は、取引の当事者が相手を評価する（星1〜5、1回だけ）。当事者でなければ ErrNotFound、評価済みなら ErrConflict。
	Rate(ctx context.Context, orderID, raterID uint64, stars uint8, comment string) error
	// ChangePrice は、まとまった金額を出品者が変える（agreed のときだけ。違えば ErrConflict）。
	// 出品者はその金額で承認したことにし、購入者の承認は取り消して知らせる。
	ChangePrice(ctx context.Context, negotiationID uint64, price uint32) error
	// PriceChanged は、まとまったあとに出品者が金額を変えたか。
	PriceChanged(ctx context.Context, negotiationID uint64) (bool, error)
	// FindOrderByNegotiation は、交渉から成立した取引（なければ ErrNotFound）。
	FindOrderByNegotiation(ctx context.Context, negotiationID uint64) (Order, error)
}
