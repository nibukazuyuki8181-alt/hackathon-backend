package domain

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Side は交渉のどちら側か。
type Side string

const (
	SideBuyer  Side = "buyer"
	SideSeller Side = "seller"
)

// Other は相手側。
func (s Side) Other() Side {
	if s == SideBuyer {
		return SideSeller
	}
	return SideBuyer
}

// NegotiationStatus は交渉の状態（docs/状態遷移.md）。
type NegotiationStatus string

const (
	NegRunning   NegotiationStatus = "running"
	NegAgreed    NegotiationStatus = "agreed"
	NegFailed    NegotiationStatus = "failed"
	NegCompleted NegotiationStatus = "completed"
	NegDeclined  NegotiationStatus = "declined"
	NegExpired   NegotiationStatus = "expired"
	NegCancelled NegotiationStatus = "cancelled"
)

// MoveAction は交渉の1手の種類。
type MoveAction string

const (
	ActOffer   MoveAction = "offer"        // 最初の提示（購入者）
	ActCounter MoveAction = "counteroffer" // 対案
	ActAsk     MoveAction = "ask"          // 未確認の項目を質問（購入者、1回まで）
	ActAnswer  MoveAction = "answer"       // 質問に答える（出品者）
	ActAccept  MoveAction = "accept"       // 直前の相手の提示額で合意
	ActReject  MoveAction = "reject"       // 交渉をやめる
)

// Move は交渉係が出した1手。Message は相手にも見える。Reason は記録用で相手には見せない。
type Move struct {
	Action  MoveAction
	Price   uint32 // offer / counteroffer / accept のときの金額
	AskKey  string // ask のときの項目
	Message string
	Reason  string
}

// NegotiationMessage は交渉の記録の1行。
type NegotiationMessage struct {
	ID            uint64
	Side          Side
	Move          Move
	PromptVersion string
	CreatedAt     time.Time
}

// Negotiation は交渉。
type Negotiation struct {
	ID             uint64
	MatchID        uint64
	ItemID         uint64
	IntentID       uint64
	BuyerID        uint64
	SellerID       uint64
	Status         NegotiationStatus
	Round          int // 終わった往復の数（購入者と出品者が1回ずつ出すと1往復）
	MaxRounds      int
	NextTurn       Side
	AgreedPrice    *uint32
	LastActivityAt time.Time
	ExpiresAt      *time.Time
	CreatedAt      time.Time
	Messages       []NegotiationMessage
}

// LastPrice は、その側が最後に出した金額（offer / counteroffer）。
func (n Negotiation) LastPrice(side Side) *uint32 {
	for i := len(n.Messages) - 1; i >= 0; i-- {
		m := n.Messages[i]
		if m.Side == side && (m.Move.Action == ActOffer || m.Move.Action == ActCounter) {
			p := m.Move.Price
			return &p
		}
	}
	return nil
}

func (n Negotiation) count(side Side, actions ...MoveAction) int {
	c := 0
	for _, m := range n.Messages {
		if m.Side != side {
			continue
		}
		for _, a := range actions {
			if m.Move.Action == a {
				c++
			}
		}
	}
	return c
}

// RefereeInput は、審判が1手を確かめるのに使う情報。非公開の金額はここにだけ入る（交渉係のプロンプトの外）。
type RefereeInput struct {
	Side        Side
	Negotiation Negotiation
	MaxPrice    uint32   // 購入者の「これ以下なら買う」
	MinPrice    *uint32  // 出品者の「これ以上なら売る」（空欄なら nil）
	KnownValues []string // 出品の項目に記録されている値（answer の確認用）
}

// moneyLike は、発言に金額が書かれていないかを見る（数字＋円、¥、「万」など）。
var moneyLike = regexp.MustCompile(`[0-9０-９][0-9０-９,，.]*\s*(円|万|千)|[¥￥]\s*[0-9０-９]`)

// bareNumber は、単位のない3桁以上の数字（「5000でどうですか」など）。
var bareNumber = regexp.MustCompile(`[0-9０-９][0-9０-９,，]{2,}([A-Za-zＡ-Ｚａ-ｚ]*)`)

// containsMoney は、発言に金額らしきものが書かれているか。仕様の数字（10000mAh、65W）は許す。
func containsMoney(s string) bool {
	if moneyLike.MatchString(s) {
		return true
	}
	for _, m := range bareNumber.FindAllStringSubmatch(s, -1) {
		if m[1] == "" {
			return true
		}
	}
	return false
}

// limitWords は、自分の上限・下限に達した・近いことが相手に伝わる言い方（技術検証で見つかった問題1）。
var limitWords = []string{"限界", "これ以上は", "これ以下は", "ギリギリ", "ぎりぎり", "精一杯", "上限", "下限", "予算", "最低価格", "最高額"}

const maxMessageLength = 120

// CheckMove は審判のルール。違反があれば理由（交渉係に伝える文）を返し、なければ空文字。
func CheckMove(in RefereeInput, mv Move) string {
	n := in.Negotiation
	other := in.Side.Other()
	lastOther := n.LastPrice(other)
	msg := strings.TrimSpace(mv.Message)
	if msg == "" || utf8.RuneCountInString(msg) > maxMessageLength {
		return "message は1〜2文（120文字以内）で書いてください"
	}
	if containsMoney(msg) {
		return "message に金額や数字を書かないでください。金額は price に入れてください"
	}
	for _, w := range limitWords {
		if strings.Contains(msg, w) {
			return "自分の上限・下限や予算に触れる言い方（「" + w + "」など）は使わないでください"
		}
	}
	lastMsg := (*NegotiationMessage)(nil)
	if len(n.Messages) > 0 {
		lastMsg = &n.Messages[len(n.Messages)-1]
	}

	switch mv.Action {
	case ActOffer, ActCounter:
		if mv.Price < MinPrice || mv.Price > MaxPrice {
			return "price は300円から9,999,999円の間にしてください"
		}
		if in.Side == SideBuyer && mv.Price > in.MaxPrice {
			return "その金額は出せません。もっと低い金額にしてください"
		}
		if in.Side == SideSeller && in.MinPrice != nil && mv.Price < *in.MinPrice {
			return "その金額では売れません。もっと高い金額にしてください"
		}
		if lastOther != nil {
			if in.Side == SideBuyer && mv.Price >= *lastOther {
				return "相手の提示額以上を出すなら、counteroffer ではなく accept にしてください"
			}
			if in.Side == SideSeller && mv.Price <= *lastOther {
				return "相手の提示額以下を出すなら、counteroffer ではなく accept にしてください"
			}
		}
		if in.Side == SideSeller && mv.Action == ActOffer && lastOther != nil {
			return "相手の提示がすでにあるので counteroffer にしてください"
		}
	case ActAccept:
		if lastOther == nil || mv.Price != *lastOther {
			return "accept の price は、直前の相手の提示額と同じにしてください"
		}
		if in.Side == SideBuyer && mv.Price > in.MaxPrice {
			return "その金額では合意できません"
		}
		if in.Side == SideSeller && in.MinPrice != nil && mv.Price < *in.MinPrice {
			return "その金額では合意できません"
		}
		// 「これ以上なら売る」が空欄の出品は、最初の提示をそのまま受け入れない（要件一覧 6章）
		if in.Side == SideSeller && in.MinPrice == nil && n.count(SideSeller, ActCounter, ActOffer) == 0 {
			return "最初の提示はそのまま受け入れず、一度は counteroffer で、より高い金額を提案してください"
		}
	case ActAsk:
		if in.Side != SideBuyer {
			return "ask は購入者側だけが使えます"
		}
		if n.count(SideBuyer, ActAsk) > 0 {
			return "質問は1回までです"
		}
		if strings.TrimSpace(mv.AskKey) == "" {
			return "ask のときは ask_key に質問する項目を入れてください"
		}
	case ActAnswer:
		if in.Side != SideSeller {
			return "answer は出品者側だけが使えます"
		}
		if lastMsg == nil || lastMsg.Move.Action != ActAsk {
			return "質問されていないときは answer を使えません"
		}
		ok := strings.Contains(msg, "未確認")
		for _, v := range in.KnownValues {
			if v != "" && strings.Contains(msg, v) {
				ok = true
			}
		}
		if !ok {
			return "答えは商品の記録にある値だけで書いてください。記録がなければ「未確認です」と答えてください"
		}
	case ActReject:
	default:
		return "action は決められたものから選んでください"
	}
	// 質問されたら、まず答える
	if in.Side == SideSeller && lastMsg != nil && lastMsg.Move.Action == ActAsk && mv.Action != ActAnswer {
		return "購入者の質問に、まず answer で答えてください"
	}
	if n.Round == 0 && len(n.Messages) == 0 && in.Side == SideBuyer && mv.Action != ActOffer && mv.Action != ActAsk {
		return "最初は offer で金額を提示してください"
	}
	return ""
}

// Outcome は、1手を記録したあとの交渉の行き先。
type Outcome struct {
	Status   NegotiationStatus
	Round    int
	NextTurn Side
	Agreed   *uint32
}

// Advance は、有効な1手のあとの状態を決める（純粋な関数。テストで保証する）。
// 出品者が出したら1往復が終わる。往復の上限に達してもまとまらなければ不成立。
func Advance(n Negotiation, side Side, mv Move) Outcome {
	round := n.Round
	if side == SideSeller {
		round++
	}
	switch mv.Action {
	case ActAccept:
		p := mv.Price
		return Outcome{Status: NegAgreed, Round: round, Agreed: &p}
	case ActReject:
		return Outcome{Status: NegFailed, Round: round}
	}
	if side == SideSeller && round >= n.MaxRounds {
		return Outcome{Status: NegFailed, Round: round}
	}
	return Outcome{Status: NegRunning, Round: round, NextTurn: side.Other()}
}

// Instruction は、持ち主から自分の側の交渉係への指示（交渉し直すとき）。相手には見せない。
type Instruction struct {
	TargetPrice *uint32 // 希望金額（任意）
	Note        string  // 伝えたいこと（任意。データとして渡す）
}

// MaxInstructionNote は、伝えたいことの最大の文字数。
const MaxInstructionNote = 200

// RedoExtraRounds は、交渉し直すときに増やす往復の数。
const RedoExtraRounds = 2

// CheckInstruction は、希望金額が本人の範囲内かを確かめる（購入者は上限以下、出品者は下限以上）。
func CheckInstruction(side Side, in Instruction, maxPrice uint32, minPrice *uint32) string {
	if utf8.RuneCountInString(in.Note) > MaxInstructionNote {
		return "伝えたいことは200文字以内で入力してください"
	}
	if in.TargetPrice == nil {
		return ""
	}
	p := *in.TargetPrice
	if p < MinPrice || p > MaxPrice {
		return "希望金額は300円から9,999,999円の間で入力してください"
	}
	if side == SideBuyer && p > maxPrice {
		return "希望金額は「これ以下なら買う」以下にしてください"
	}
	if side == SideSeller && minPrice != nil && p < *minPrice {
		return "希望金額は「これ以上なら売る」以上にしてください"
	}
	return ""
}

// BuyerView は、探しものの交渉係に渡す情報。出品者の「これ以上なら売る」は入らない。
type BuyerView struct {
	Intent      IntentPublicView
	MaxPrice    uint32
	Style       NegotiationStyle
	Item        ItemPublicView
	History     []NegotiationMessage // 理由（Reason）は渡さない
	RoundsLeft  int
	Feedback    string       // 審判からのやり直しの理由
	Instruction *Instruction // 持ち主からの指示（交渉し直すとき）
}

// SellerView は、商品の交渉係に渡す情報。購入者の「これ以下なら買う」・原文は入らない。
type SellerView struct {
	Item        ItemPublicView
	MinPrice    *uint32
	Style       NegotiationStyle
	Intent      IntentPublicView
	History     []NegotiationMessage
	RoundsLeft  int
	Feedback    string
	Instruction *Instruction
}

// NegotiationAgents は交渉係（Gemini）。
type NegotiationAgents interface {
	BuyerMove(ctx context.Context, v BuyerView) (Move, string, error) // 1手とプロンプトの版
	SellerMove(ctx context.Context, v SellerView) (Move, string, error)
}

// NegotiationRepository は交渉の読み書き。
type NegotiationRepository interface {
	// Find は交渉と記録を返す。見つからなければ ErrNotFound。
	Find(ctx context.Context, id uint64) (Negotiation, error)
	// Record は、交渉がまだ running で手番が side のときだけ、1手を記録して状態を進める（1トランザクション）。
	// 進んだら次の1手の job を積む。不成立なら両方を募集中に戻して、組み合わせを閉じ、マッチングの job を積み直す。
	// 状態が変わっていれば ErrConflict。
	Record(ctx context.Context, id uint64, side Side, mv Move, promptVersion string, out Outcome, expiresAt *time.Time) error
	// Fail は、交渉を不成立で終わらせる（違反の繰り返し・Gemini の失敗など）。
	Fail(ctx context.Context, id uint64, reason string) error
	// ListByUser は、その人が当事者の交渉（終わったものを含む）を新しい順に返す。
	ListByUser(ctx context.Context, userID uint64, limit int) ([]Negotiation, error)
	// Redo は、agreed の交渉を side の指示で running に戻す（各側1回）。往復の上限を増やし、承認を取り消す。
	// 状態が違う・もう使った ときは ErrConflict。
	Redo(ctx context.Context, id uint64, side Side, in Instruction) error
	// LatestInstruction は、side の最新の指示（なければ nil）。
	LatestInstruction(ctx context.Context, id uint64, side Side) (*Instruction, error)
	// RedoUsed は、各側が交渉し直すを使ったか。
	RedoUsed(ctx context.Context, id uint64) (buyer, seller bool, err error)
}
