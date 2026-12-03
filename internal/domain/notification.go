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
	NotifyAgreed        NotificationType = "agreed"           // 両方へ: 金額がまとまった。確認してください
	NotifyRedoRequested NotificationType = "redo_requested"   // 相手へ: 交渉し直しになった
	NotifyCompleted     NotificationType = "completed"        // 両方へ: 取引が成立した
	NotifyFailed        NotificationType = "failed"           // 両方へ: まとまらなかった（また探しに出かける）
	NotifyDeclined      NotificationType = "declined"         // 両方へ: 見送られた
	NotifyExpired       NotificationType = "expired"          // 両方へ: 確認の期限が切れた
	NotifyShipped       NotificationType = "shipped"          // 購入者へ: 発送された
	NotifyPriceChanged  NotificationType = "price_changed"    // 購入者へ: まとまったあと、出品者が金額を変えた
	NotifyDelivered     NotificationType = "delivered"        // 出品者へ: 購入者が受け取った
	NotifyCancelAsked   NotificationType = "cancel_requested" // 相手へ: キャンセルの申請が届いた
	NotifyCancelled     NotificationType = "cancelled"        // 申請した人へ: 相手が同意して、取引を取り消した
	NotifyCancelDenied  NotificationType = "cancel_rejected"  // 申請した人へ: 相手が申請を断った
	NotifyMessage       NotificationType = "message"          // 相手へ: メッセージが届いた（RefID は会話。読むまでは1件にまとめる）
)

// Notification はお知らせ1件。RefID は交渉（negotiations.id）か取引（orders.id）。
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
			NotifyAgreed:        "A price was agreed. Please review it",
			NotifyRedoRequested: "The other side restarted the negotiation",
			NotifyCompleted:     "The deal is done",
			NotifyFailed:        "No agreement this time",
			NotifyDeclined:      "This deal was passed on",
			NotifyExpired:       "The review deadline has passed",
			NotifyShipped:       "Your item has been shipped",
			NotifyPriceChanged:  "The seller changed the price. Please review it",
			NotifyDelivered:     "The buyer received the item. Please leave a rating",
			NotifyCancelAsked:   "A cancellation request arrived",
			NotifyCancelled:     "The deal was cancelled",
			NotifyCancelDenied:  "Your cancellation request was declined",
			NotifyMessage:       "You have a new message from your trading partner",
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
		NotifyAgreed:        "金額がまとまりました。内容を確かめてください",
		NotifyRedoRequested: "相手が交渉し直しを始めました",
		NotifyCompleted:     "取引が成立しました",
		NotifyFailed:        "今回はまとまりませんでした",
		NotifyDeclined:      "今回の取引は見送られました",
		NotifyExpired:       "確認の期限が過ぎました",
		NotifyShipped:       "商品が発送されました",
		NotifyPriceChanged:  "出品者が金額を変えました。内容を確かめてください",
		NotifyDelivered:     "購入者が商品を受け取りました。評価をしてください",
		NotifyCancelAsked:   "取引のキャンセルの申請が届きました",
		NotifyCancelled:     "取引がキャンセルされました",
		NotifyCancelDenied:  "キャンセルの申請が断られました",
		NotifyMessage:       "取引の相手からメッセージが届きました",
	}[t]
	if subject == "" {
		subject = "お知らせがあります"
	}
	body := subject + "\n\n" +
		"くわしくはアプリで確かめてください。\n" + url + "\n\n" +
		"このメールは wanted から自動で送っています。"
	return Mail{Subject: "【wanted】" + subject, Body: body}
}
