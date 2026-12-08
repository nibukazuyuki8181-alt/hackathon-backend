package domain

import (
	"context"
	"time"
)

// NotificationType はお知らせの種類。画面とメールの文はこの種類から作る（相手の非公開の情報は入れない）。
type NotificationType string

const (
	NotifyBuyerFound    NotificationType = "buyer_found"      // 出品者へ: 買い手が見つかり、金額の相談を始めた
	NotifyItemFound     NotificationType = "item_found"       // 購入者へ: 探しものに合う商品が見つかり、相談を始めた
	NotifyAgreed        NotificationType = "agreed"           // 購入者へ: 金額がまとまった。購入手続きをしてください
	NotifyRedoRequested NotificationType = "redo_requested"   // 出品者へ: 購入者が交渉し直しを始めた（12/8 から出さない。前に出したお知らせの表示のために残す）
	NotifySold          NotificationType = "sold"             // 出品者へ: 売れた。発送してください（RefID は取引）
	NotifyPurchased     NotificationType = "purchased"        // 購入者へ: 購入した（RefID は取引）
	NotifyFailed        NotificationType = "failed"           // 両方へ: まとまらなかった（また探しに出かける）
	NotifyDeclined      NotificationType = "declined"         // 両方へ: 購入者が見送った
	NotifyExpired       NotificationType = "expired"          // 購入手続きの期限が切れた（12/7 で期限をなくしたので、もう出さない。前のお知らせの表示のために残す）
	NotifySoldOut       NotificationType = "sold_out"         // 購入者へ: 金額がまとまっていた商品が、先にほかの人に売れた（RefID は交渉）
	NotifyShipped       NotificationType = "shipped"          // 購入者へ: 発送された
	NotifyDelivered     NotificationType = "delivered"        // 出品者へ: 購入者が受け取った
	NotifyCancelAsked   NotificationType = "cancel_requested" // 相手へ: キャンセルの申請が届いた
	NotifyCancelled     NotificationType = "cancelled"        // 申請した人へ: 相手が同意して、取引を取り消した
	NotifyCancelDenied  NotificationType = "cancel_rejected"  // 申請した人へ: 相手が申請を断った
	NotifyMessage       NotificationType = "message"          // 相手へ: メッセージが届いた（RefID は会話。読むまでは1件にまとめる）
)

// Notification はお知らせ1件。RefID は種類ごとに、交渉（negotiations.id）・取引（orders.id）・会話（conversations.id）。
type Notification struct {
	ID        uint64
	UserID    uint64
	Type      NotificationType
	RefID     uint64
	ReadAt    *time.Time
	EmailedAt *time.Time
	CreatedAt time.Time
}

// NotificationRepository はお知らせの読み書き（作るのは各状態の変更と同じトランザクションの中）。
type NotificationRepository interface {
	List(ctx context.Context, userID uint64, limit int) ([]Notification, error)
	Unread(ctx context.Context, userID uint64) (int, error)
	MarkAllRead(ctx context.Context, userID uint64) error
	Find(ctx context.Context, id uint64) (Notification, error)
	MarkEmailed(ctx context.Context, id uint64) error
}

// Mail は送るメール。
type Mail struct {
	Subject string
	Body    string
}

// Mailer はメールの送り口（SMTP など）。差し替えられるようにインターフェースにする。
type Mailer interface {
	Send(ctx context.Context, to string, m Mail) error
}

// MailFor は、お知らせの種類からメールの件名と本文を作る。金額などの非公開の情報は入れない。
// lang が en なら英語で、それ以外は日本語で書く。
func MailFor(t NotificationType, url string, lang Lang) Mail {
	if lang == LangEn {
		subject := map[NotificationType]string{
			NotifyBuyerFound:    "A buyer was found",
			NotifyItemFound:     "An item matching your want was found",
			NotifyAgreed:        "A price was agreed. Please complete your purchase",
			NotifyRedoRequested: "The buyer restarted the negotiation",
			NotifySold:          "Your item sold. Please ship it",
			NotifyPurchased:     "Your purchase is complete",
			NotifyFailed:        "No agreement this time. We are still looking for a match",
			NotifyDeclined:      "No agreement this time. We are still looking for a match",
			NotifyExpired:       "The purchase deadline passed without an agreement. We are still looking for a match",
			NotifySoldOut:       "The item sold out. We are still looking for another match",
			NotifyShipped:       "Your item has been shipped",
			NotifyDelivered:     "The buyer received the item",
			NotifyCancelAsked:   "A cancellation request arrived",
			NotifyCancelled:     "The deal was cancelled and refunded",
			NotifyCancelDenied:  "Your cancellation request was declined",
			NotifyMessage:       "You have a new message",
		}[t]
		if subject == "" {
			subject = "You have a new notification"
		}
		body := subject + "\n\n" +
			"See the details in the app.\n" + url + "\n\n" +
			"This email was sent automatically by wanted."
		return Mail{Subject: "[wanted] " + subject, Body: body}
	}
	subject := map[NotificationType]string{
		NotifyBuyerFound:    "買い手が見つかりました",
		NotifyItemFound:     "探しものに合う商品が見つかりました",
		NotifyAgreed:        "金額がまとまりました。購入手続きをしてください",
		NotifyRedoRequested: "購入者が交渉し直しを始めました",
		NotifySold:          "売れました。発送してください",
		NotifyPurchased:     "購入しました",
		NotifyFailed:        "まとまりませんでした。引き続き相手を探しています",
		NotifyDeclined:      "まとまりませんでした。引き続き相手を探しています",
		NotifyExpired:       "購入手続きの期限が過ぎ、まとまりませんでした。引き続き相手を探しています",
		NotifySoldOut:       "売り切れました。引き続きほかの商品を探しています",
		NotifyShipped:       "商品が発送されました",
		NotifyDelivered:     "購入者が商品を受け取りました",
		NotifyCancelAsked:   "取引のキャンセルの申請が届きました",
		NotifyCancelled:     "取引が取り消されました（返金済み）",
		NotifyCancelDenied:  "キャンセルの申請が断られました",
		NotifyMessage:       "新着メッセージがあります",
	}[t]
	if subject == "" {
		subject = "お知らせがあります"
	}
	body := subject + "\n\n" +
		"くわしくはアプリで確かめてください。\n" + url + "\n\n" +
		"このメールは wanted から自動で送っています。"
	return Mail{Subject: "【wanted】" + subject, Body: body}
}
