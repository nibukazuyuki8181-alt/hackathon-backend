package domain

import (
	"context"
	"time"
)

// MaxMessageBody は、メッセージの最大の文字数。
const MaxMessageBody = 1000

// Conversation は、金額がまとまった2人の会話（M4）。交渉ごとに1つ。
// 確認待ち・交渉し直し中・取引の成立後は送れる。まとまらずに終わったら読むだけ。
type Conversation struct {
	ID                uint64
	NegotiationID     uint64
	NegotiationStatus NegotiationStatus
	OrderID           uint64 // 取引が成立していなければ 0
	BuyerID           uint64
	SellerID          uint64
	ItemID            uint64 // 会話の商品（返信アシストに商品の情報を渡すのに使う）
	ItemName          string
	ItemImage         string // 先頭の写真のオブジェクト名
	Last              *Message

	// Price は、まとまった金額。取引が成立していればその金額、確認待ちなら合意した金額。それ以外（交渉し直し中・まとまらずに終わった）は nil
	Price *uint32
	// 取引が成立しているときだけ入る（返信アシストに取引の段階を渡すのに使う）
	OrderStatus       OrderStatus
	CancelRequestedBy *Side      // 取り消しを申請した側（申請中のときだけ）
	ShipDeadline      *time.Time // 発送の期限
}

// Open は、メッセージを送れるか。
func (c Conversation) Open() bool {
	switch c.NegotiationStatus {
	case NegAgreed, NegRunning, NegCompleted:
		return true
	}
	return false
}

// VisibleTo は、その人にこの会話を見せてよいか（当事者でなければ見せない）。
// 出品者には、購入の前の会話は、購入者が1通でも送るまで見せない（12/8）。会話は金額がまとまった時点で作られるので、
// 先に見せると、売れる前の出品者に「この人とまとまった」ことが伝わってしまう（出品者に見せるのは人数だけ）。
// 購入者が質問を送れば、出品者はその会話を開いて答えられる（出品者から先に送ることはできない）。
func (c Conversation) VisibleTo(userID uint64) bool {
	switch userID {
	case c.BuyerID:
		return true
	case c.SellerID:
		return c.OrderID != 0 || c.Last != nil
	}
	return false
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
	// RecentMessages は、新しいほうから最大 limit 件のメッセージを、古い順に返す（返信アシストに渡す）。
	RecentMessages(ctx context.Context, conversationID uint64, limit int) ([]Message, error)
	// Send はメッセージを保存し、相手に新着メッセージのお知らせを出す（同じ会話の未読があれば時刻だけ新しくする）。
	Send(ctx context.Context, m Message) (Message, error)
	// MarkRead は、その会話の新着メッセージのお知らせを既読にする。
	MarkRead(ctx context.Context, conversationID, userID uint64) error
}

// MessageMailInterval は、同じ会話の未読のお知らせについて、メールをもう一度送るまでの間隔。
// 1通ごとに送ると多すぎるので、前に送ってからこの時間が過ぎたときだけ送り直す。
const MessageMailInterval = 10 * time.Minute

// ShouldMailMessageAgain は、未読のお知らせが残っている会話に新しいメッセージが来たとき、メールを送り直すか。
// まだ送っていない（emailedAt が nil。送る job が待っている）なら送り直さない。
func ShouldMailMessageAgain(emailedAt *time.Time, now time.Time) bool {
	return emailedAt != nil && now.Sub(*emailedAt) >= MessageMailInterval
}
