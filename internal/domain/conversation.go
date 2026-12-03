package domain

import (
	"context"
	"time"
)

// MaxMessageBody は、メッセージの最大の文字数。
const MaxMessageBody = 1000

// Conversation は、取引が成立した2人の会話（M4）。
type Conversation struct {
	ID        uint64
	OrderID   uint64
	BuyerID   uint64
	SellerID  uint64
	ItemName  string
	ItemImage string // 先頭の写真のオブジェクト名
	Last      *Message
}

// Message はメッセージ1件。
type Message struct {
	ID             uint64
	ConversationID uint64
	SenderID       uint64
	Body           string
	CreatedAt      time.Time
}

// ConversationRepository は会話とメッセージの読み書き。
type ConversationRepository interface {
	// Find は見つからなければ ErrNotFound。
	Find(ctx context.Context, id uint64) (Conversation, error)
	// ListByUser は、その人が当事者の会話を、新しいメッセージ順に返す。
	ListByUser(ctx context.Context, userID uint64) ([]Conversation, error)
	// Messages は、afterID より新しいメッセージを古い順に最大 limit 件。
	Messages(ctx context.Context, conversationID, afterID uint64, limit int) ([]Message, error)
	Send(ctx context.Context, m Message) (Message, error)
}
