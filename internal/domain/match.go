package domain

import (
	"context"
	"regexp"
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

// moneyInText は、文の中の金額（数字＋円、¥＋数字など）。相手側に渡す説明文から伏せる。
var moneyInText = regexp.MustCompile(`[0-9０-９][0-9０-９,，.]*\s*(円|万円|万|千円)|[¥￥]\s*[0-9０-９][0-9０-９,，]*`)

// MaskMoney は、文の中の金額を「［金額］」に置き換える。
func MaskMoney(s string) string {
	return moneyInText.ReplaceAllString(s, "［金額］")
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

// JudgeMatchInput は一致の判定の入力。
type JudgeMatchInput struct {
	Intent IntentPublicView
	Item   ItemPublicView
}

// MatchJudgement は一致の判定の結果。
type MatchJudgement struct {
	Status          MatchStatus // match / possible / no_match のどれか
	UnconfirmedKeys []string    // 必ずほしい条件のうち、出品で確かめられなかったもの
	PreferredHits   int         // あればうれしい条件のうち、満たしているものの数
	Reason          string      // 記録用（画面には出さない）
}

// NormalizeJudgement は AI の判定を検証する。知らない状態は no_match にする。
func NormalizeJudgement(j MatchJudgement, in JudgeMatchInput) MatchJudgement {
	switch j.Status {
	case MatchYes, MatchPossible, MatchNo:
	default:
		j.Status = MatchNo
	}
	if j.Status == MatchYes && len(j.UnconfirmedKeys) > 0 {
		j.Status = MatchPossible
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
	OverlapWidth  uint32
	PreferredHits int
	RegisteredAt  time.Time // 相手（候補の側）が登録した日時
}

// RankCandidates は、交渉相手を選ぶ順に並べる（要件一覧 6章）:
// 一致の確かさ（一致 > 一致の可能性あり）→ あればうれしい条件の一致数 → 金額の重なりの幅 → 登録の早さ。
// （12/3 変更: 希望により合う相手を、金額の重なりより先にする）
func RankCandidates(cs []Candidate) []Candidate {
	out := append([]Candidate{}, cs...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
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

// MatchRepository はマッチングの読み書き。
type MatchRepository interface {
	// CandidateIntents は、出品に合いそうな探しもの（categoryIDs のどれか＝出品の分類かその上・募集中・本人以外）を最大 limit 件。
	// 外すのは、不一致・金額が重ならない・閉じた組み合わせと、交渉の記録がある組み合わせだけ。
	// 一致・一致の可能性ありの判定が残っている組み合わせは、候補に残す（StoredJudgement で使い直す）。
	CandidateIntents(ctx context.Context, item Item, categoryIDs []uint32, limit int) ([]Intent, error)
	// CandidateItems は、探しものに合いそうな出品（categoryIDs のどれか＝探しものの分類かその下・募集中・売却の打診を受付中・金額が空欄でない・
	// 本人以外）を最大 limit 件。外す組み合わせは CandidateIntents と同じ。
	CandidateItems(ctx context.Context, intent Intent, categoryIDs []uint32, limit int) ([]ItemDetail, error)
	// StoredJudgement は、その組み合わせに残っている「一致」「一致の可能性あり」の判定（なければ ok=false）。
	// あれば Gemini を呼び直さずに候補として使う。
	StoredJudgement(ctx context.Context, itemID, intentID uint64) (j MatchJudgement, ok bool, err error)
	// SaveMatch は判定を保存する（同じ組み合わせがあれば何もしない）。
	SaveMatch(ctx context.Context, itemID, intentID uint64, j MatchJudgement) (matchID uint64, err error)
	// StartNegotiation は、出品と探しものの行をロックして両方が募集中なら交渉中にし、交渉を作って最初の1手の job を積む。
	// どちらかがもう募集中でなければ ok=false。
	StartNegotiation(ctx context.Context, c Candidate, maxRounds int) (negotiationID uint64, ok bool, err error)
	CountRunningNegotiations(ctx context.Context) (int, error)
}
