package domain

import (
	"context"
	"sort"
	"time"
)

// MatchStatus は、出品と探しものの組み合わせの判定。
type MatchStatus string

const (
	MatchYes       MatchStatus = "match"      // 一致
	MatchPossible  MatchStatus = "possible"   // 一致の可能性あり（必ずほしい条件の一部が未確認）
	MatchNo        MatchStatus = "no_match"   // 不一致
	MatchNoOverlap MatchStatus = "no_overlap" // 金額の範囲が重ならない
	MatchClosed    MatchStatus = "closed"     // 不成立で終わった組み合わせ（再マッチングしない）
)

// conditionRank は、商品の状態の良い順の順位（0 が新品）。
func conditionRank(c Condition) int {
	for i, x := range Conditions {
		if x.Value == c {
			return i
		}
	}
	return len(Conditions)
}

// MeetsCondition は、商品の状態が「これ以上」の希望を満たすか。
func MeetsCondition(item, desired Condition) bool {
	return conditionRank(item) <= conditionRank(desired)
}

// PriceOverlap は、金額の範囲が重なるか（買う上限 ≥ 売る下限）。重なる幅も返す。
func PriceOverlap(minPrice, maxPrice uint32) (ok bool, width uint32) {
	if maxPrice < minPrice {
		return false, 0
	}
	return true, maxPrice - minPrice
}

// ItemPublicView は、相手側（探しものの交渉係・一致の判定）に渡してよい出品の情報。
// 「これ以上なら売る」金額・交渉の進め方は入れない。説明文の金額は伏せる。
type ItemPublicView struct {
	CategoryName string
	Name         string
	Condition    Condition
	Attributes   []Attribute
	Description  string
	Knowledge    string // 下調べ（公開情報の要約）
}

// NewItemPublicView は ItemDetail から作る。
func NewItemPublicView(d ItemDetail, categoryName string) ItemPublicView {
	return ItemPublicView{CategoryName: categoryName, Name: d.Name, Condition: d.Condition, Attributes: d.Attributes,
		Description: MaskMoney(d.Description), Knowledge: MaskMoney(d.Knowledge)}
}

// IntentPublicView は、相手側（出品の交渉係・一致の判定）に渡してよい探しものの情報。
// 原文・「これ以下なら買う」金額・交渉の進め方は入れない。
type IntentPublicView struct {
	Required         []Criterion
	Preferred        []Criterion
	DesiredCondition Condition
	Summary          string
}

// NewIntentPublicView は Intent から作る。
func NewIntentPublicView(in Intent) IntentPublicView {
	return IntentPublicView{Required: in.Conditions.Required, Preferred: in.Conditions.Preferred,
		DesiredCondition: in.Conditions.DesiredCondition, Summary: MaskMoney(in.Conditions.Summary)}
}

// JudgeMatchInput は採点の入力。
type JudgeMatchInput struct {
	Intent IntentPublicView
	Item   ItemPublicView
	// IntentText は、購入者が書いた文章（文中の金額は伏せる）。「父へのプレゼント」のような、条件に直しきれない要望を読むために、
	// 採点係（どちらの側でもない）にだけ渡す。交渉係には渡さない。
	IntentText string
	// IntentCategory は、探しものの分類の名前（目安。分類が違っても、要望に合えばよい）。
	IntentCategory string
}

// NewJudgeMatchInput は、採点の入力を作る。
func NewJudgeMatchInput(in Intent, intentCategory string, item ItemDetail, itemCategory string) JudgeMatchInput {
	return JudgeMatchInput{Intent: NewIntentPublicView(in), Item: NewItemPublicView(item, itemCategory),
		IntentText: MaskMoney(in.OriginalText), IntentCategory: intentCategory}
}

// DefaultMatchMinScore は、交渉に進む点数の下限の既定値（MATCH_MIN_SCORE）。
// 12/6 に、相手役の出品239件に、ざっくりした要望を含む探しもの18個を当てて決めた（実装指示 L 章の表）。
// ちょうど 70 点は「かろうじて合う」もの（雨の日にボストンバッグ など）が多く、75 点以上に、明らかに合わないものはなかった。
const DefaultMatchMinScore = 75

// MatchJudgement は採点の結果。
// 12/6 から、AI は 0〜100 の点数（Score）を返し、Status は点数から Go が決める（NormalizeJudgement）。
type MatchJudgement struct {
	Status          MatchStatus // match / possible / no_match のどれか（点数と、確かめられなかった条件から決める）
	Score           int         // 探しものの要望に、どれだけ合うか（0〜100）
	Scored          bool        // AI が採点した（Score が意味を持つ）。Go のふるいで決めた判定は false
	Similarity      float64     // 1段目（Embedding）の類似度（記録用。使わなかったときは 0）
	UnconfirmedKeys []string    // 必ずほしい条件のうち、出品で確かめられなかったもの
	PreferredHits   int         // あればうれしい条件のうち、満たしているものの数
	Reason          string      // 記録用（画面には出さない）
}

// NormalizeJudgement は AI の採点を検証して、状態を決める。
//   - 点数は 0〜100 に収める
//   - 点数が minScore に届かなければ no_match（交渉しない。判定は残すので、条件・内容が変わるまで採点し直さない）
//   - 届いていて、確かめられなかった「必ずほしい」条件があれば possible、なければ match
func NormalizeJudgement(j MatchJudgement, in JudgeMatchInput, minScore int) MatchJudgement {
	if j.Score < 0 {
		j.Score = 0
	}
	if j.Score > 100 {
		j.Score = 100
	}
	switch {
	case j.Score < minScore:
		j.Status = MatchNo
	case len(j.UnconfirmedKeys) > 0:
		j.Status = MatchPossible
	default:
		j.Status = MatchYes
	}
	if j.PreferredHits < 0 {
		j.PreferredHits = 0
	}
	if j.PreferredHits > len(in.Intent.Preferred) {
		j.PreferredHits = len(in.Intent.Preferred)
	}
	if j.UnconfirmedKeys == nil {
		j.UnconfirmedKeys = []string{}
	}
	j.Reason = truncate(j.Reason, 500)
	return j
}

// Candidate は、交渉相手の候補（一致または一致の可能性あり）。
type Candidate struct {
	MatchID       uint64
	ItemID        uint64
	IntentID      uint64
	Status        MatchStatus
	Score         int // 採点の点数（0〜100）
	OverlapWidth  uint32
	PreferredHits int
	RegisteredAt  time.Time // 相手（候補の側）が登録した日時
}

// RankCandidates は、交渉相手を選ぶ順に並べる（要件一覧 6章）:
// 採点の点数 → 一致の確かさ（一致 > 一致の可能性あり）→ あればうれしい条件の一致数 → 金額の重なりの幅 → 登録の早さ。
// （12/3 変更: 希望により合う相手を、金額の重なりより先にする。12/6 変更: 点数をいちばん先にする）
func RankCandidates(cs []Candidate) []Candidate {
	out := append([]Candidate{}, cs...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if (a.Status == MatchYes) != (b.Status == MatchYes) {
			return a.Status == MatchYes
		}
		if a.PreferredHits != b.PreferredHits {
			return a.PreferredHits > b.PreferredHits
		}
		if a.OverlapWidth != b.OverlapWidth {
			return a.OverlapWidth > b.OverlapWidth
		}
		return a.RegisteredAt.Before(b.RegisteredAt)
	})
	return out
}

// MatchLimits は、同時に進める交渉の数の上限（12/5 決定: 交渉は1人ずつではなく、複数の相手と同時に進める）。
// 空き枠は、その探しもの・出品の進行中（running / agreed）の交渉の数で判定する（items / purchase_intents の状態では排他しない）。
type MatchLimits struct {
	PerIntent int // 1つの探しものに同時に並べる商品の数（相談中＋金額がまとまったもの）
	PerItem   int // 1つの出品が同時に交渉する購入希望者の数
}

const (
	// DefaultIntentParallel は、1つの探しものに同時に並べる商品の数の既定値（INTENT_MAX_PARALLEL）。
	DefaultIntentParallel = 9
	// DefaultItemParallel は、1つの出品が同時に交渉する購入希望者の数の既定値（ITEM_MAX_PARALLEL）。
	DefaultItemParallel = 9
)

// OrDefault は、0 以下の値を既定値に直す。
func (l MatchLimits) OrDefault() MatchLimits {
	if l.PerIntent <= 0 {
		l.PerIntent = DefaultIntentParallel
	}
	if l.PerItem <= 0 {
		l.PerItem = DefaultItemParallel
	}
	return l
}

// StartResult は、交渉を始めようとした結果。
type StartResult int

const (
	StartOK          StartResult = iota + 1 // 始めた
	StartItemFull                           // 出品の枠が埋まっている（その出品のほかの候補も始められない）
	StartIntentFull                         // 探しものの枠が埋まっている（その探しもののほかの候補も始められない）
	StartUnavailable                        // どちらかが募集中でない・この組み合わせはもう交渉した
)

// EligibleItem / EligibleIntent は、ふるい（募集中・自分のもの・相手役どうし・ブロック・枠・閉じた組み合わせ）を通った相手。
// 分類では絞っていない。金額の重なりと商品の状態は、これを使って Go で確かめる（EligibleItem.Sieve）。
type EligibleItem struct {
	ID           uint64
	CategoryID   uint32
	MinPrice     uint32
	Condition    Condition
	RegisteredAt time.Time
	Judged       bool // 「一致」「一致の可能性あり」の判定が残っている（採点し直さずに候補にする）
	RuledOut     bool // この組み合わせは、もう候補にならない（不一致・金額が重ならない・閉じた・交渉した）。類似度の順位には数える
}

type EligibleIntent struct {
	ID               uint64
	CategoryID       uint32
	MaxPrice         uint32
	DesiredCondition Condition
	RegisteredAt     time.Time
	Judged           bool
	RuledOut         bool
}

// MatchRepository はマッチングの読み書き。
type MatchRepository interface {
	// EligibleItems は、探しものの相手になりうる出品のすべて（募集中・売却の打診を受付中・金額が空欄でない・本人以外・
	// 進行中の交渉が perItem 件より少ない）。分類では絞らない（12/6 から。分類をまたぐ要望を拾うため）。登録の早い順。
	// 外す組み合わせ: テスト用アカウントどうし・どちらかが相手を避ける設定をしている組み合わせ。
	// 判定が「不一致」「金額が重ならない」・閉じた・交渉の記録がある組み合わせは、外さずに RuledOut を立てて返す（類似度の順位に数えるため）。
	EligibleItems(ctx context.Context, intent Intent, perItem int) ([]EligibleItem, error)
	// EligibleIntents は、出品の相手になりうる探しもののすべて（募集中・本人以外・進行中の交渉が perIntent 件より少ない）。
	// 分類では絞らない。外す組み合わせと RuledOut は EligibleItems と同じ。登録の早い順。
	EligibleIntents(ctx context.Context, item Item, perIntent int) ([]EligibleIntent, error)
	// StoredJudgement は、その組み合わせに残っている「一致」「一致の可能性あり」の判定（なければ ok=false）。
	// あれば Gemini を呼び直さずに候補として使う。条件を変えた・止めたために取り消してあった組み合わせは、判定し直すので ok=false。
	StoredJudgement(ctx context.Context, itemID, intentID uint64) (j MatchJudgement, ok bool, err error)
	// SaveMatch は判定を保存する（同じ組み合わせがあれば何もしない）。
	// ただし、条件を変えた・止めたために取り消してあった組み合わせは、判定し直した結果に書きかえる。
	SaveMatch(ctx context.Context, itemID, intentID uint64, j MatchJudgement) (matchID uint64, err error)
	// StartNegotiation は、出品と探しものの行をロックして、両方が募集中で、どちらにも空き枠（limits）があれば、
	// 交渉を作って最初の1手の job を積む。始められなければ、その理由を返す（StartItemFull / StartIntentFull / StartUnavailable）。
	// 条件を変えた・止めたために取り消してあった組み合わせ（交渉が cancelled で、組み合わせが閉じていない）は、同じ交渉を最初からやり直す。
	StartNegotiation(ctx context.Context, c Candidate, maxRounds int, limits MatchLimits) (negotiationID uint64, result StartResult, err error)
	// CountRunningNegotiations は、全体で進行中（running）の交渉の数（Gemini を呼びすぎないための上限に使う）。
	CountRunningNegotiations(ctx context.Context) (int, error)
}
