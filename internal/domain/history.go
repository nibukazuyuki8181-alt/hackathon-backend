package domain

import (
	"context"
	"time"
)

// HistoryPartner は、取引の履歴の見本に出てくる相手（デモ用。Firebase には作らないので、誰もログインできない）。
type HistoryPartner struct {
	Email       string
	DisplayName string
	Bio         string
	CreatedAt   time.Time
}

// HistoryTrade は、デモ用アカウントに入れる、過去の取引1件（発表の準備用）。
// 出品・探しもの・交渉・取引・メッセージ・評価・お知らせを、決めた日時でまとめて作る。
type HistoryTrade struct {
	BuyerID, SellerID uint64

	CategoryID     uint32
	ItemName       string
	Condition      Condition
	Description    string
	Attributes     map[string]string
	ImageObject    string // 用意してある商品写真（seed/items/…）
	MinPrice       uint32
	ShippingMethod ShippingMethod

	WantText    string // 購入者の探しもの
	WantSummary string
	WantMax     uint32

	Price      uint32
	Status     OrderStatus // delivered / shipped / awaiting_shipment
	ListedAt   time.Time
	WantedAt   time.Time
	OrderedAt  time.Time
	ShippedAt  *time.Time
	ReceivedAt *time.Time
	ShipTo     Address

	Moves    []HistoryMove
	Messages []HistoryMessage
	Ratings  []HistoryRating
	Notices  []HistoryNotice
}

// HistoryListing は、デモ用アカウントに入れる、出品中の商品1件（12/12）。
// ふつうの出品と違い、相手探し（match_item）の job は積まない（相手役が自動で買って、すぐ売れてしまわないように）。
type HistoryListing struct {
	OwnerID          uint64
	CategoryID       uint32
	ItemName         string
	Condition        Condition
	Description      string
	Attributes       map[string]string
	ImageObject      string
	MinPrice         uint32
	NegotiationStyle NegotiationStyle
	ShippingMethod   ShippingMethod
	ListedAt         time.Time
}

// HistoryMove は、交渉係どうしのやりとり1手。
type HistoryMove struct {
	Side    Side
	Action  MoveAction
	Price   uint32
	Message string
	At      time.Time
}

// HistoryMessage は、取引の相手とのメッセージ1通。
type HistoryMessage struct {
	SenderID uint64
	Body     string
	At       time.Time
}

// HistoryRating は、取引のあとの評価。
type HistoryRating struct {
	RaterID, RateeID uint64
	Stars            int
	Comment          string
	At               time.Time
}

// HistoryNotice は、お知らせ。OnConversation なら RefID は会話、そうでなければ取引。
type HistoryNotice struct {
	UserID         uint64
	Type           NotificationType
	OnConversation bool
	At             time.Time
	Read           bool
}

// HistoryRepository は、取引の履歴の見本を DB に入れる。
type HistoryRepository interface {
	// EnsurePartner は、相手のアカウントを探し、なければ作る（表示名と紹介文はいつも書き直す）。
	EnsurePartner(ctx context.Context, p HistoryPartner) (uint64, error)
	// HasTradesWith は、userID がこの相手たちと取引したことがあるか（2回目に入れないため）。
	HasTradesWith(ctx context.Context, userID uint64, partnerIDs []uint64) (bool, error)
	// Insert は、取引をまとめて1つのトランザクションで入れる。
	Insert(ctx context.Context, trades []HistoryTrade) error
	// SetCreatedAtNoLaterThan は、会員の登録日を since より後なら since にする（数か月使っている様子に合わせる）。
	SetCreatedAtNoLaterThan(ctx context.Context, userID uint64, since time.Time) error
	// InsertListings は、出品中の商品を入れる。同じ名前の出品中の商品がすでにあれば入れない。入れた数を返す。
	InsertListings(ctx context.Context, listings []HistoryListing) (int, error)
	// RenameUser は、表示名を変える（相手役の名前の変更用）。
	RenameUser(ctx context.Context, email, displayName string) error
}
