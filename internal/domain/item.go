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
	ItemActive ItemStatus = "active"
	// ItemNegotiating は、12/5 から DB には入れない（交渉は複数の相手と同時に進めるので、状態では排他しない）。
	// API の応答の status にだけ使う（進行中の交渉が1件でもあれば negotiating。ItemDisplayStatus）。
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
// MinPrice は必須（12/4 決定）。nil は、必須にする前に空欄で登録された出品だけ。
// 空欄の出品は相手を探さず、持ち主に「金額を決めてください」と出す。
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

	// 出品禁止物のルール: 「確かめてから出品」の分類（なければ空）と、出品者が「当てはまらないことを確かめました」と答えた日時
	// （電池を内蔵する製品は確かめを求めないので、分類だけが入る）
	RestrictionCode        RestrictionCode
	RestrictionConfirmedAt *time.Time
	// HasRequest は、商品からのお願い（未確認の PSE マークを確かめたい など）が残っているか
	HasRequest bool
	// NegotiatingCount は金額を相談中（running）の購入希望者の数、MatchedCount は金額がまとまって購入を待っている（agreed）人数。
	// 交渉の件数ではなく、購入者の重複を除いた人数。出品者に見せてよいのは、この人数だけ（それぞれの金額は、売れるまで見せない）
	NegotiatingCount int
	MatchedCount     int
}

// OpenNegotiations は、進行中（相談中＋金額がまとまっている）の交渉の相手の人数（枠の正確な判定は、交渉を始めるときに件数で行う）。
func (it Item) OpenNegotiations() int { return it.NegotiatingCount + it.MatchedCount }

// ItemDisplayStatus は、API の応答に入れる出品の状態。募集中で、進行中の交渉が1件でもあれば negotiating（表示用）。
func ItemDisplayStatus(it Item) ItemStatus {
	if it.Status == ItemActive && it.OpenNegotiations() > 0 {
		return ItemNegotiating
	}
	return it.Status
}

// ItemRestriction は、出品に記録する「確かめてから出品」の分類と、確かめた日時（確かめを求めない分類なら nil）。
type ItemRestriction struct {
	Code        RestrictionCode
	ConfirmedAt *time.Time
}

// ItemDetail は、出品と項目・写真をまとめたもの。
type ItemDetail struct {
	Item
	Attributes []Attribute
	Images     []ItemImage
	// NegotiationID は、進行中の交渉のうち、いちばん新しいもの（互換のために残す。出品者は、売れるまで交渉の中身を見られない）
	NegotiationID *uint64
	// NegotiationStatus は、進行中の交渉のまとめ（agreed＝金額がまとまって購入を待っている人がいる / running＝相談中だけ）。なければ空
	NegotiationStatus NegotiationStatus
	// ConversationID は、この出品の、いま有効なやりとり（金額がまとまった相手とのメッセージ）。なければ nil。
	// 有効＝確認待ち・交渉し直し中か、成立した取引（取り消されたものは除く）の、いちばん新しいもの
	ConversationID *uint64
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
	NegotiationStyle *NegotiationStyle
	ShippingMethod   *ShippingMethod
	ShippingPayer    *ShippingPayer
	AcceptOffers     *bool
	Restriction      *ItemRestriction // 出品禁止物のルールの記録を書き換える（nil なら変えない）
}

// AffectsMatching は、マッチングをやり直す必要がある変更かどうか。
func (c ItemChanges) AffectsMatching() bool {
	return c.Name != nil || c.Condition != nil || c.Description != nil || c.Attributes != nil || c.MinPrice != nil ||
		(c.AcceptOffers != nil && *c.AcceptOffers)
}

// ChangesContent は、購入希望者が確かめる内容（商品名・状態・説明・項目）を変えるかどうか。
// 変えたら、進行中の交渉をいったん取り消して、判定からやり直す。
func (c ItemChanges) ChangesContent() bool {
	return c.Name != nil || c.Condition != nil || c.Description != nil || c.Attributes != nil
}

// StopsOffers は、売却の打診を止める変更かどうか（進行中の交渉を取り消す）。
func (c ItemChanges) StopsOffers() bool { return c.AcceptOffers != nil && !*c.AcceptOffers }

// OnlyAcceptOffers は、売却の打診の停止・再開だけの変更かどうか。
func (c ItemChanges) OnlyAcceptOffers() bool {
	return c.Name == nil && c.Condition == nil && c.Description == nil && c.Attributes == nil &&
		c.MinPrice == nil && c.NegotiationStyle == nil && c.ShippingMethod == nil && c.ShippingPayer == nil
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
	// 進行中の交渉は、変更に合わせて同じトランザクションで取り消す（組み合わせは閉じないので、判定し直して、もう一度交渉できる）:
	//   - 内容（商品名・状態・説明・項目）を変えた／売却の打診を止めた → すべて取り消す
	//   - 「これ以上なら売る」を上げた → まとまっていた交渉のうち、新しい金額を下回るものだけ取り消す（相談中のものは、次の1手から新しい金額で続く）
	// 金額がまとまっていた購入者には知らせる。
	Update(ctx context.Context, id uint64, version uint32, ch ItemChanges, rematch bool) error
	// Delete は削除済みにし、進行中の交渉をすべて取り消す。売れていれば ErrConflict。
	Delete(ctx context.Context, id uint64) error
	CountCreatedSince(ctx context.Context, ownerID uint64, since time.Time) (int, error)
	// AddImages は、出品に、本人がアップロードした（まだどの出品にも使っていない）写真を足す（1トランザクション）。
	// 足せるのは、募集中の出品（金額を相談中の相手がいてもよい）。金額がまとまって購入を待っている人が1人でもいる間は ErrItemNegotiating
	// （購入者が確かめている内容を、途中で変えないため）。売れた・削除した出品は ErrItemUnavailable。
	// attrs が nil でなければ、項目をそれに置きかえ、解決した「商品からのお願い」を片づける。confirmed は今回確認済みになった項目のキー。
	//   - 相談中の相手がいない: 交渉に進まなかった組み合わせの判定を消して、下調べからやり直す（PATCH で項目を変えたときと同じ）
	//   - 相談中の相手がいる: 探し直しはしない。交渉に進まなかった組み合わせの判定だけを消す（進行中の交渉とその判定には触れない）。進行中の交渉の「確かめられなかった項目」から confirmed を外す
	//     （交渉係は毎回の1手で出品の項目を読み直すので、次の1手から新しい項目が渡る）
	// 合計が上限を超えるなら ErrTooManyImages、使えない写真（ほかの出品に使われている・他人の写真）があれば ErrConflict。
	AddImages(ctx context.Context, itemID, ownerID uint64, imageIDs []uint64, attrs *[]Attribute, confirmed []string) error
}
