package domain

import (
	"context"
	"strings"
	"time"
)

// 返信アシスト（POST /conversations/{id}/reply-suggestions）。
// これまでのやりとりと取引の段階から、呼んだ人の立場で送る返信の文案を Gemini に作らせる。
// 利用者は文案を選び、直してから自分で送る（自動では送らない）。本文も文案も保存しない（DB にもログにも残さない）。

const (
	// MaxReplyContextMessages は、Gemini に渡す直近のメッセージの数。
	MaxReplyContextMessages = 10
	// MaxReplyContextBody は、Gemini に渡すメッセージ1通の最大の文字数（超えた分は切る）。
	MaxReplyContextBody = 300
	// MaxReplySuggestions は、返す文案の数の上限。
	MaxReplySuggestions = 3
	// MaxReplySuggestionLength は、文案1つの最大の文字数（超えた分は切る。プロンプトでは120字以内にさせる）。
	MaxReplySuggestionLength = 200
)

// ReplyStage は、返信の文案を作るときに渡す取引の段階。
type ReplyStage string

const (
	ReplyBeforePurchase   ReplyStage = "before_purchase"   // 金額がまとまり、購入の手続きの前
	ReplyRenegotiating    ReplyStage = "renegotiating"     // 金額を交渉し直している
	ReplyAwaitingShipment ReplyStage = "awaiting_shipment" // 支払い済み・発送待ち
	ReplyShipped          ReplyStage = "shipped"           // 発送済み・受け取り待ち
	ReplyDelivered        ReplyStage = "delivered"         // 受け取り済み（取引は終わった）
	ReplyCancelRequested  ReplyStage = "cancel_requested"  // 取り消しを申請中（相手の回答を待っている）
	ReplyCancelled        ReplyStage = "cancelled"         // 取引は取り消された
)

// ReplyStageOf は、会話から取引の段階を決める。送れる会話（Conversation.Open）に使う。
func ReplyStageOf(c Conversation) ReplyStage {
	switch {
	case c.OrderID == 0 && c.NegotiationStatus == NegRunning:
		return ReplyRenegotiating
	case c.OrderID == 0:
		return ReplyBeforePurchase
	case c.OrderStatus == OrderCancelled:
		return ReplyCancelled
	case c.OrderStatus == OrderDelivered:
		return ReplyDelivered
	case c.CancelRequestedBy != nil:
		return ReplyCancelRequested
	case c.OrderStatus == OrderShipped:
		return ReplyShipped
	}
	return ReplyAwaitingShipment
}

// ReplyTurn は、Gemini に渡すメッセージ1通。
type ReplyTurn struct {
	Mine bool // 文案を頼んだ人が送ったものか
	Body string
}

// ReplyInput は、Gemini に渡す返信アシストの入力。相手の名前・住所・非公開の金額は入れない。
type ReplyInput struct {
	Role              Side       // 文案を頼んだ人の立場（出品者 / 購入者）
	ItemName          string     // 商品名
	Price             *uint32    // まとまった金額（なければ nil）
	Stage             ReplyStage // 取引の段階
	CancelRequestedBy *Side      // 取り消しを申請した側（申請中のときだけ）
	ShipDeadline      *time.Time // 発送の期限（発送待ちのときだけ）
	Now               time.Time  // いま（「明日」などの目安に使う）
	Lang              Lang       // 返信の言語（ReplyLang で決める。会話の言語。メッセージがなければ、頼んだ人のお知らせの言語）
	Messages          []ReplyTurn
	// Item は、出品の公開の情報（状態・説明・項目）。購入の前の質問に、書いてあることで答えるのに使う（12/7）。読めなければ nil
	Item *ReplyItem
}

// ReplyItem は、返信アシストに渡す出品の公開の情報。説明の中の金額は伏せる。
type ReplyItem struct {
	Condition   Condition
	Description string
	Attributes  []Attribute
}

// ReplySuggester は、返信の文案を作る（Gemini）。
type ReplySuggester interface {
	// SuggestReplies は、文案をそのまま返す。NormalizeReplySuggestions を通してから使う。
	SuggestReplies(ctx context.Context, in ReplyInput) ([]string, error)
}

// ReplyContext は、直近のメッセージ（古い順）を、Gemini に渡す形にする。
// 新しい MaxReplyContextMessages 通だけ使い、各本文は MaxReplyContextBody 文字で切る。
func ReplyContext(msgs []Message, me uint64) []ReplyTurn {
	if len(msgs) > MaxReplyContextMessages {
		msgs = msgs[len(msgs)-MaxReplyContextMessages:]
	}
	out := make([]ReplyTurn, 0, len(msgs))
	for _, m := range msgs {
		body := strings.TrimSpace(truncate(strings.TrimSpace(m.Body), MaxReplyContextBody))
		if body == "" {
			continue
		}
		out = append(out, ReplyTurn{Mine: m.SenderID == me, Body: body})
	}
	return out
}

// ReplyLang は、返信の文案を書く言語を決める（モデルに判断させず、Go で決める）。
// いちばん新しい相手のメッセージ（なければ、いちばん新しい自分のメッセージ）に、かな・漢字があれば日本語、
// なくて英字があれば英語。メッセージがない・どちらもないときは fallback（頼んだ人のお知らせの言語）。
func ReplyLang(msgs []ReplyTurn, fallback Lang) Lang {
	pick := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if !msgs[i].Mine {
			pick = i
			break
		}
	}
	if pick < 0 {
		pick = len(msgs) - 1
	}
	if pick < 0 {
		return fallback
	}
	letters := false
	for _, r := range msgs[pick].Body {
		switch {
		case (r >= 0x3040 && r <= 0x30FF) || (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0xFF66 && r <= 0xFF9F):
			return LangJa
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			letters = true
		}
	}
	if letters {
		return LangEn
	}
	return fallback
}

// NormalizeReplySuggestions は、Gemini の文案を、利用者に出してよい形にする。AI の出力は、ここを通してから返す。
//   - 改行は空白に直し（入力欄は1行）、前後の空白を除く。空の文案は捨てる
//   - 送ろうとすると止められる文案（連絡先の交換・アプリの外での支払い。CheckMessage）は捨てる
//   - MaxReplySuggestionLength 文字で切り、同じ文案は1つにし、最大 MaxReplySuggestions 個
//
// 必ず nil でない配列を返す（0個なら、呼び出し側が失敗として扱う）。
func NormalizeReplySuggestions(raw []string) []string {
	out := make([]string, 0, MaxReplySuggestions)
	for _, s := range raw {
		if len(out) == MaxReplySuggestions {
			break
		}
		s = strings.TrimSpace(strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' || r == '\t' }), " "))
		if s == "" {
			continue
		}
		if _, blocked := CheckMessage(s); blocked {
			continue
		}
		s = strings.TrimSpace(truncate(s, MaxReplySuggestionLength))
		if contains(out, s) {
			continue
		}
		out = append(out, s)
	}
	return out
}
