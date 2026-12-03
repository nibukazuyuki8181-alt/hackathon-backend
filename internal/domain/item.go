package domain

import (
	"context"
	"time"
)

// NegotiationStyle は交渉の進め方。用意した3つから選ぶだけで、利用者の文章は入らない。
type NegotiationStyle string

const (
	StyleQuick    NegotiationStyle = "quick"    // 早くまとめる
	StyleBalanced NegotiationStyle = "balanced" // バランス（標準）
	StyleFirm     NegotiationStyle = "firm"     // じっくり交渉
)

// Valid は、決まった値かどうか。
func (s NegotiationStyle) Valid() bool {
	return s == StyleQuick || s == StyleBalanced || s == StyleFirm
}

// ItemStatus は出品の状態（docs/状態遷移.md）。
type ItemStatus string

const (
	ItemActive      ItemStatus = "active"
	ItemNegotiating ItemStatus = "negotiating"
	ItemSold        ItemStatus = "sold"
	ItemDeleted     ItemStatus = "deleted"
)

const (
	// MinPrice は「これ以上なら売る」金額の下限（円）。
	MinPrice = 300
	// MaxPrice は金額の上限（円）。
	MaxPrice = 9_999_999
)

// Item は出品。MinPrice と NegotiationStyle は本人と、その商品の交渉係にしか渡さない。
// MinPrice が nil（空欄）なら、交渉係はできるだけ高く売る方針で相談し、最後に出品者が金額を確認して決める。
type Item struct {
	ID               uint64
	OwnerID          uint64
	CategoryID       uint32
	Name             string
	Condition        Condition
	Description      string
	Knowledge        string // 下調べ（その商品の公開情報の要約）。特定できなければ空
	MinPrice         *uint32
	NegotiationStyle NegotiationStyle
	ShippingMethod   ShippingMethod // 配送方法（未定でもよい）
	ShippingPayer    ShippingPayer  // 送料の負担（既定は出品者負担）
	Status           ItemStatus
	AcceptOffers     bool
	Version          uint32
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// ItemDetail は、出品と項目・写真をまとめたもの。
type ItemDetail struct {
	Item
	Attributes    []Attribute
	Images        []ItemImage
	NegotiationID *uint64 // 交渉中・確認待ちの交渉
}

// ItemSummary は一覧の1行。
type ItemSummary struct {
	Item
	MainImage *ItemImage
}

// ItemChanges は出品の変更。nil の項目は変えない。
type ItemChanges struct {
	Name             *string
	Condition        *Condition
	Description      *string
	Attributes       *[]Attribute
	MinPrice         *uint32
	ClearMinPrice    bool // 「これ以上なら売る」を空欄に戻す
	NegotiationStyle *NegotiationStyle
	ShippingMethod   *ShippingMethod
	ShippingPayer    *ShippingPayer
	AcceptOffers     *bool
}

// AffectsMatching は、マッチングをやり直す必要がある変更かどうか。
func (c ItemChanges) AffectsMatching() bool {
	return c.Name != nil || c.Condition != nil || c.Description != nil || c.Attributes != nil || c.MinPrice != nil || c.ClearMinPrice ||
		(c.AcceptOffers != nil && *c.AcceptOffers)
}

// OnlyAcceptOffers は、売却の打診の停止・再開だけの変更かどうか（交渉中でもできる）。
func (c ItemChanges) OnlyAcceptOffers() bool {
	return c.Name == nil && c.Condition == nil && c.Description == nil && c.Attributes == nil &&
		c.MinPrice == nil && !c.ClearMinPrice && c.NegotiationStyle == nil && c.ShippingMethod == nil && c.ShippingPayer == nil
}

// ErrConflict は、状態が変わっていて実行できないとき（楽観ロックの失敗、写真がすでに使われている など）。
var ErrConflict = errorString("conflict")

type errorString string

func (e errorString) Error() string { return string(e) }

// ItemRepository は出品の読み書き。
type ItemRepository interface {
	// Create は、出品・項目を保存し、写真を結び付け、マッチングの job を積む（1トランザクション）。
	// 写真が他の出品に使われていれば ErrConflict。
	Create(ctx context.Context, item Item, attrs []Attribute, imageIDs []uint64) (Item, error)
	// FindDetail は見つからなければ ErrNotFound（削除済みも含む）。
	FindDetail(ctx context.Context, id uint64) (ItemDetail, error)
	ListByOwner(ctx context.Context, ownerID uint64) ([]ItemSummary, error)
	// Update は version が一致するときだけ変える（違えば ErrConflict）。rematch なら job を積む。
	Update(ctx context.Context, id uint64, version uint32, ch ItemChanges, rematch bool) error
	// Delete は削除済みにし、進行中の交渉を取り消す。売れていれば ErrConflict。
	Delete(ctx context.Context, id uint64) error
	CountCreatedSince(ctx context.Context, ownerID uint64, since time.Time) (int, error)
}
