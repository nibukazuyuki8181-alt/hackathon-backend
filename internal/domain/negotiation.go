package domain

import (
	"context"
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
	// EndReason は、取り消された（cancelled）交渉の、終わった理由。それ以外・分からないときは空
	EndReason EndReason
}

// EndReason は、取り消された交渉の、終わった理由。購入者が、終わった候補をあとから開いたときに区別するのに使う。
type EndReason string

const (
	EndSoldOut     EndReason = "sold_out"     // 同じ商品を、先にほかの人が買った
	EndBoughtOther EndReason = "bought_other" // 購入者が、同じ探しものでほかの商品を買った
	EndChanged     EndReason = "changed"      // 出品者か購入者が、内容・条件・金額を変えた／止めた／削除した
)

// ParseEndReason は、保存してある文字列を理由に直す（決まった値でなければ空）。
func ParseEndReason(s string) EndReason {
	switch r := EndReason(s); r {
	case EndSoldOut, EndBoughtOther, EndChanged:
		return r
	}
	return ""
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
	MinPrice    uint32   // 出品者の「これ以上なら売る」（必須。空欄の出品は交渉に入れない）
	KnownValues []string // 出品の項目に記録されている値（answer の確認用）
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
		if in.Side == SideSeller && mv.Price < in.MinPrice {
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
		if in.Side == SideSeller && mv.Price < in.MinPrice {
			return "その金額では合意できません"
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

// NormalizeMove は、相手の提示額で合意しているのと同じ提示を、合意（accept）に直す（12/8 交渉の自動評価で見つけた弱点）。
// 出品者が、購入者の直前の提示額「以下」の金額を対案に出す（購入者は「以上」）のは、相手の金額をのむのと同じ。
// 審判はこれを使い分けの誤りとして止めるので、交渉係が2回続けると、範囲が重なっていても不成立になっていた。
// 直したあとの金額は相手の提示額そのもの。それが本人の範囲の内側（出品者は下限以上・購入者は上限以下）のときだけ直す。
// 金額や手の種類のほかの誤りは直さない（審判がそのまま止める）。
// 交渉係の発言は対案のつもりで書かれている（「この金額でご検討ください」など）ので、合意に直したときは、合意の一言に差し替える。
func NormalizeMove(in RefereeInput, mv Move) Move {
	if mv.Action != ActOffer && mv.Action != ActCounter {
		return mv
	}
	last := in.Negotiation.LastPrice(in.Side.Other())
	if last == nil {
		return mv
	}
	switch in.Side {
	case SideSeller:
		if mv.Price <= *last && *last >= in.MinPrice {
			mv.Action, mv.Price, mv.Message = ActAccept, *last, normalizedAcceptMessage[SideSeller]
		}
	case SideBuyer:
		if mv.Price >= *last && *last <= in.MaxPrice {
			mv.Action, mv.Price, mv.Message = ActAccept, *last, normalizedAcceptMessage[SideBuyer]
		}
	}
	return mv
}

// normalizedAcceptMessage は、対案を合意に直したときに相手に見せる一言（金額・数字は入れない）。
var normalizedAcceptMessage = map[Side]string{
	SideSeller: "ご提示いただいた金額でお譲りします。どうぞよろしくお願いいたします。",
	SideBuyer:  "ご提示いただいた金額で購入させていただきます。どうぞよろしくお願いいたします。",
}

// StaleAccept は、accept された提示が、もう有効でないか。
// 交渉の途中で、出品者が「これ以上なら売る」を上げた・購入者が「これ以下なら買う」を下げたとき、
// 前に出した提示が、いまの本人の範囲から外れていることがある。その提示では合意させない（交渉を終わらせる）。
func StaleAccept(in RefereeInput, mv Move) bool {
	if mv.Action != ActAccept {
		return false
	}
	if in.Side == SideBuyer {
		return mv.Price < in.MinPrice // 出品者の前の提示が、いまの下限を下回っている
	}
	return mv.Price > in.MaxPrice // 購入者の前の提示が、いまの上限を上回っている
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

// Instruction は、購入者から探しものの交渉係への指示（交渉し直すとき）。相手には見せない。
type Instruction struct {
	TargetPrice *uint32 // 希望金額（任意）
	Note        string  // 伝えたいこと（任意。データとして渡す）
}

// MaxInstructionNote は、伝えたいことの最大の文字数。
const MaxInstructionNote = 200

// RedoExtraRounds は、交渉し直すときに増やす往復の数。
const RedoExtraRounds = 2

// CheckInstruction は、希望金額が購入者の範囲内（「これ以下なら買う」以下）かを確かめる。
func CheckInstruction(in Instruction, maxPrice uint32) string {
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
	if p > maxPrice {
		return "希望金額は「これ以下なら買う」以下にしてください"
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
	MinPrice    uint32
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
	// Record は、交渉がまだ running で手番が side、交渉係の発言の数が seen（この1手を考え始めたときの数）のままのときだけ、
	// 1手を記録して状態を進める（1トランザクション）。
	// 進んだら次の1手の job を積む。不成立なら組み合わせを閉じ、空いた枠で次の相手を探すように、マッチングの job を積み直す。
	// 状態が変わっていれば ErrConflict。まとまる1手の金額が、いまの出品の下限に届かないとき（考えている間に出品者が下限を上げた）も、
	// 記録せずに交渉を取り消して ErrConflict。
	Record(ctx context.Context, id uint64, side Side, seen int, mv Move, promptVersion string, out Outcome) error
	// Fail は、交渉を不成立で終わらせる（違反の繰り返し・Gemini の失敗など）。
	Fail(ctx context.Context, id uint64, reason string) error
	// ListByUser は、その人が当事者の交渉（終わったものを含む）を新しい順に返す。
	ListByUser(ctx context.Context, userID uint64, limit int) ([]Negotiation, error)
	// Redo は、agreed の交渉を購入者の指示で running に戻す（1回だけ）。往復の上限を増やし、承認を取り消す。
	// 状態が違う・もう使った ときは ErrConflict。
	Redo(ctx context.Context, id uint64, in Instruction) error
	// LatestInstruction は、side の最新の指示（なければ nil）。交渉し直せるのは購入者だけなので、出品者側は古い記録にしかない。
	LatestInstruction(ctx context.Context, id uint64, side Side) (*Instruction, error)
	// RedoUsed は、購入者が交渉し直すを使ったか。
	RedoUsed(ctx context.Context, id uint64) (bool, error)
}
