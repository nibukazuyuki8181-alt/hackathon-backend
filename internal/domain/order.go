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

// Order は成立した取引（購入者の承認＝購入で作られる。決済はモックで、実際の請求はしない）。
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

	PaymentStatus PaymentStatus // 支払いの状態（モック）
	PaidAt        *time.Time
	RefundedAt    *time.Time // 取り消しが成立して返金した日時

	PayoutStatus     PayoutStatus     // 預かった代金の状態（受け取りで出品者の売上になる）
	ShipDeadline     *time.Time       // 発送の期限（購入の確定から7日）
	AutoCompleteAt   *time.Time       // 受け取りの確認がなくても自動で完了する日時（発送から9日。未発送なら nil）
	CancelReasonCode CancelReasonCode // 取り消しの申請の理由（申請がなければ空）
}

// PaymentStatus は支払いの状態。決済はモックで、実際の請求・返金はしない。
type PaymentStatus string

const (
	PaymentPaid     PaymentStatus = "paid"
	PaymentRefunded PaymentStatus = "refunded"
)

// 購入（購入者の承認）ができない理由。usecase が画面に出すエラーに直す。
var (
	ErrNotAgreed       = errorString("negotiation is not agreed")   // もう確認待ちではない（見送り・期限切れ・購入済み・交渉し直し中）
	ErrPriceChanged    = errorString("agreed price changed")        // 画面で見ていた金額と、いまの合意金額が違う
	ErrAddressRequired = errorString("buyer address is required")   // 購入者の住所が未登録
	ErrPaymentRequired = errorString("buyer payment is required")   // 購入者の支払い方法が未登録
	ErrAlreadySold     = errorString("item is already sold")        // 同じ商品がすでに売れた
	ErrItemUnavailable = errorString("item is no longer available") // 出品が取り下げられた・下限の金額を満たさない
)

// PurchaseCheck は、購入を確定してよいかを確かめる（純粋な関数。行をロックした中で読んだ値を渡す）。
// 確かめる順は、売り切れ → 状態 → 金額 → 住所 → 支払い方法 → 商品。requireProfile が false（相手役）なら住所・支払い方法は見ない。
// 同じ商品を複数の人が同時に交渉するので、先にほかの人が買っていたら（商品が売却済みで、この交渉は自分の購入で終わったものではない）、
// 交渉の状態より先に「売り切れ」と答える。
type PurchaseCheck struct {
	Status         NegotiationStatus
	AgreedPrice    *uint32
	ExpectedPrice  uint32
	RequireProfile bool
	HasAddress     bool
	HasPayment     bool
	ItemStatus     ItemStatus
	MinPrice       *uint32
}

// Err は、購入できない理由（できるなら nil）。
func (c PurchaseCheck) Err() error {
	switch {
	case c.ItemStatus == ItemSold && c.Status != NegCompleted:
		return ErrAlreadySold
	case c.Status != NegAgreed || c.AgreedPrice == nil:
		return ErrNotAgreed
	case *c.AgreedPrice != c.ExpectedPrice:
		return ErrPriceChanged
	case c.RequireProfile && !c.HasAddress:
		return ErrAddressRequired
	case c.RequireProfile && !c.HasPayment:
		return ErrPaymentRequired
	case c.ItemStatus == ItemSold:
		return ErrAlreadySold
	case c.ItemStatus == ItemDeleted:
		return ErrItemUnavailable
	case c.MinPrice == nil || *c.AgreedPrice < *c.MinPrice:
		// 出品者が同意したのは「この金額以上なら確認なしで売れる」。下限がない・下回る合意では売らない
		return ErrItemUnavailable
	}
	return nil
}

// ExpiryWait は、期限切れの job が早く動いたとき、期限まであとどれだけ待つか（もう期限か、期限がなければ 0）。
func ExpiryWait(expiresAt *time.Time, now time.Time) time.Duration {
	if expiresAt == nil || !expiresAt.After(now) {
		return 0
	}
	return expiresAt.Sub(now)
}

// ReviewRepository は、まとまった交渉の確認（購入・見送り・期限切れ）と取引の読み書き。
type ReviewRepository interface {
	// Approve は購入者の承認＝購入。出品 → 探しもの → 交渉 の順に行をロックした中で expectedPrice といまの合意金額を比べ、
	// 取引（支払い済み）と会話を作り、出品を売却済み・探しものを見つかった・交渉を completed にする。
	// 買えるのは、いちばん早く購入した人（金額の高さは関係ない）。同じ商品は二重に売れない（出品の行のロックと orders の一意制約）。
	// 同じトランザクションで、① 同じ商品のほかの進行中の交渉を「売り切れ」で終え（金額がまとまっていた購入者には知らせ、その探しものは次の候補を探す）、
	// ② 買った探しもののほかの進行中の交渉を終える（その商品は募集を続ける）。どちらの組み合わせも、もうマッチングしない。
	// できないときは ErrAlreadySold / ErrNotAgreed / ErrPriceChanged / ErrAddressRequired /
	// ErrPaymentRequired / ErrItemUnavailable。requireProfile が false なら住所・支払い方法がなくても通す（相手役）。
	// shipDeadline は発送の期限。代金は預かり（held）にする。
	Approve(ctx context.Context, negotiationID uint64, expectedPrice uint32, requireProfile bool, shipDeadline time.Time) (orderID uint64, err error)
	// Decline は見送り。agreed のときだけ declined にして、空いた枠で、出品と探しものがそれぞれ次の相手を探す。
	Decline(ctx context.Context, negotiationID uint64) error
	// Expire は、期限を過ぎた agreed の交渉を expired にして、空いた枠で、出品と探しものがそれぞれ次の相手を探す。
	// 期限前なら何もせず、ok=false といまの期限（expiresAt）を返す。もう agreed でなければ ok=false・expiresAt=nil。
	Expire(ctx context.Context, negotiationID uint64, now time.Time) (ok bool, expiresAt *time.Time, err error)
	// OverdueAgreed は、期限を過ぎたのに agreed のままの交渉（最大 limit 件）。
	OverdueAgreed(ctx context.Context, now time.Time, limit int) ([]uint64, error)
	// Approvals は、購入者・出品者の承認の有無と、一致の判定で確かめられなかった項目。
	Approvals(ctx context.Context, negotiationID uint64) (buyer, seller bool, unconfirmed []string, err error)
	ListOrders(ctx context.Context, userID uint64) ([]Order, error)
	// Ship は出品者が「発送した」にする。出品者本人で発送待ちのときだけ。
	// autoCompleteAt（受け取りの確認がなくても自動で完了する日時）を残し、その時刻に動く仕事（auto_complete_order）を積む。
	Ship(ctx context.Context, orderID, sellerID uint64, autoCompleteAt time.Time) error
	// FindOrderByNegotiation は、交渉から成立した取引（なければ ErrNotFound）。
	FindOrderByNegotiation(ctx context.Context, negotiationID uint64) (Order, error)
}
