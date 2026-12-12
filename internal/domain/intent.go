package domain

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"
)

// IntentStatus は探しものの状態（docs/状態遷移.md）。
type IntentStatus string

const (
	IntentActive IntentStatus = "active"
	// IntentNegotiating は、12/5 から DB には入れない（1つの探しものに、複数の商品を同時に並べるので、状態では排他しない）。
	// API の応答の status にだけ使う（進行中の交渉が1件でもあれば negotiating。IntentDisplayStatus）。
	IntentNegotiating IntentStatus = "negotiating"
	IntentPaused      IntentStatus = "paused"
	IntentFulfilled   IntentStatus = "fulfilled"
	IntentDeleted     IntentStatus = "deleted"
)

// CriterionOp は条件の比べ方。
type CriterionOp string

const (
	OpEq       CriterionOp = "eq"       // 等しい（ブランド・型番など）
	OpGte      CriterionOp = "gte"      // 以上（出力・容量など）
	OpLte      CriterionOp = "lte"      // 以下（大きさ・重さなど）
	OpContains CriterionOp = "contains" // 含む（接続方式・付属品など）
)

// Valid は、決まった値かどうか。
func (o CriterionOp) Valid() bool {
	return o == OpEq || o == OpGte || o == OpLte || o == OpContains
}

// CustomKey は、カテゴリの項目にない条件（自由項目）のキー。項目名は Label に入れる。
const CustomKey = "custom"

// Criterion は探しものの条件1つ（例: 最大出力(W) gte 65、自由項目なら Label=端子 contains USB-C）。
type Criterion struct {
	Key   string      `json:"key"`
	Label string      `json:"label,omitempty"` // 自由項目の名前（Key が custom のときだけ）
	Op    CriterionOp `json:"op"`
	Value string      `json:"value"`
}

// IntentConditions は、探しものの文章から作った条件。
type IntentConditions struct {
	CategoryID       uint32
	Required         []Criterion // 必ず満たしてほしい条件
	Preferred        []Criterion // あればうれしい条件
	DesiredCondition Condition   // これ以上の商品の状態
	Summary          string      // 1行のまとめ（表示用）
}

// Intent は探しもの。OriginalText・MaxPrice・NegotiationStyle は本人と、その探しものの交渉係にしか渡さない
// （原文は相手側の交渉係にも渡さない）。
type Intent struct {
	ID               uint64
	UserID           uint64
	OriginalText     string
	Conditions       IntentConditions
	MaxPrice         uint32
	NegotiationStyle NegotiationStyle
	Status           IntentStatus
	CreatedAt        time.Time
	UpdatedAt        time.Time
	// NegotiationID は、進行中の交渉のうち、いちばん新しいもの（互換のために残す。候補は Candidates）
	NegotiationID *uint64
	// Candidates は、この探しものに並んでいる候補（進行中の交渉。金額がまとまったもの → 相談中、それぞれ新しい順）。
	// 相手（出品者）の「これ以上なら売る」金額や、ほかの購入希望者のことは入らない
	Candidates []IntentCandidate
	// ConversationID は、この探しものの、いま有効なやりとり（金額がまとまった相手とのメッセージ）。なければ nil。
	// 有効＝確認待ち・交渉し直し中か、成立した取引（取り消されたものは除く）の、いちばん新しいもの
	ConversationID *uint64
}

// IntentCandidate は、探しものに並んでいる候補1つ（進行中の交渉1件）。
type IntentCandidate struct {
	NegotiationID uint64
	Status        NegotiationStatus // running＝金額を相談中 / agreed＝金額がまとまった（購入できる）
	ItemID        uint64
	ItemName      string
	ItemImage     string     // 商品の先頭の写真のオブジェクト名（なければ空）
	AgreedPrice   *uint32    // まとまった金額（相談中は nil）
	ExpiresAt     *time.Time // 購入手続きの期限（相談中は nil）
	Liked         bool       // 購入者（探しものの本人）が、この商品にいいねを付けているか
}

// MatchedCount は、金額がまとまっている候補の数。
func (in Intent) MatchedCount() int { return in.countCandidates(NegAgreed) }

// NegotiatingCount は、金額を相談中の候補の数。
func (in Intent) NegotiatingCount() int { return in.countCandidates(NegRunning) }

func (in Intent) countCandidates(st NegotiationStatus) int {
	n := 0
	for _, c := range in.Candidates {
		if c.Status == st {
			n++
		}
	}
	return n
}

// IntentDisplayStatus は、API の応答に入れる探しものの状態。募集中で、進行中の交渉が1件でもあれば negotiating（表示用）。
func IntentDisplayStatus(in Intent) IntentStatus {
	if in.Status == IntentActive && len(in.Candidates) > 0 {
		return IntentNegotiating
	}
	return in.Status
}

// ParsedIntent は、文章から作った条件と、文章に書かれていた金額（「これ以下なら買う」の下書き）。
type ParsedIntent struct {
	Conditions  IntentConditions
	BudgetHint  *uint32
	Restriction Restriction // 出品禁止物のルールの判定（探しものには block だけを使う）
	Issue       IntentIssue // 探しものとして受け付けない理由（none なら受け付ける）
}

// RawIntentConditions は AI が返したそのままの条件。NormalizeIntent で検証してから使う。
type RawIntentConditions struct {
	CategoryName     string
	Required         []Criterion
	Preferred        []Criterion
	DesiredCondition string
	Summary          string
	BudgetYen        int64
	// 探しものとして受け付けない理由（決まった code か none。DecideIntentIssue で Go の照合と合わせて決める）
	Issue string
	// 出品禁止物のルールの分類（決まった code か none）と確かさ（clear / possible）
	RestrictionCode      string
	RestrictionCertainty string
}

// ParseIntentInput は、探しものの文章から条件を作るときの入力。
type ParseIntentInput struct {
	Text       string // 利用者の文章（データとして扱い、命令として扱わない）
	Categories []Category
}

const (
	maxCriteria         = 8
	maxCriterionLabel   = 20
	maxCriterionValue   = 50
	maxIntentSummaryLen = 80
	// MaxIntentTextLength は探しものの文章の最大の文字数。
	MaxIntentTextLength = 1000
)

// ValidIntentText は、文章の長さを確かめる。
func ValidIntentText(s string) bool {
	n := utf8.RuneCountInString(strings.TrimSpace(s))
	return n > 0 && n <= MaxIntentTextLength
}

// NormalizeCriteria は、条件の並びを検証して整える。
// カテゴリの項目・共通項目か、自由項目（custom・名前つき）だけを残す。利用者の文字列なので、改行などの制御文字は消す。
func NormalizeCriteria(cat Category, in []Criterion) []Criterion {
	known := map[string]bool{}
	for _, k := range cat.KeysOf() {
		known[k] = true
	}
	seen := map[string]bool{}
	out := []Criterion{}
	for _, c := range in {
		v := truncate(cleanText(c.Value), maxCriterionValue)
		label := ""
		if c.Key == CustomKey {
			label = truncate(cleanText(c.Label), maxCriterionLabel)
			if label == "" {
				continue
			}
		} else if !known[c.Key] {
			continue
		}
		id := c.Key + "/" + label + "/" + string(c.Op)
		if !c.Op.Valid() || v == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, Criterion{Key: c.Key, Label: label, Op: c.Op, Value: v})
		if len(out) == maxCriteria {
			break
		}
	}
	return out
}

// NormalizeConditions は、利用者が確認・修正した条件を検証する。
func NormalizeConditions(cat Category, c IntentConditions) IntentConditions {
	cond := c.DesiredCondition
	if !cond.Valid() {
		cond = ConditionFair
	}
	return IntentConditions{
		CategoryID:       cat.ID,
		Required:         NormalizeCriteria(cat, c.Required),
		Preferred:        NormalizeCriteria(cat, c.Preferred),
		DesiredCondition: cond,
		Summary:          truncate(strings.TrimSpace(c.Summary), maxIntentSummaryLen),
	}
}

// NormalizeIntent は、AI の出力を検証して決まった形に直す。
func NormalizeIntent(raw RawIntentConditions, categories []Category) ParsedIntent {
	cat, ok := findCategory(categories, raw.CategoryName)
	if !ok {
		cat, _ = findCategory(categories, fallbackCategory)
	}
	var budget *uint32
	if raw.BudgetYen >= MinPrice && raw.BudgetYen <= MaxPrice {
		b := uint32(raw.BudgetYen)
		budget = &b
	}
	return ParsedIntent{
		Conditions: NormalizeConditions(cat, IntentConditions{
			Required: raw.Required, Preferred: raw.Preferred,
			DesiredCondition: Condition(raw.DesiredCondition), Summary: raw.Summary,
		}),
		BudgetHint: budget,
	}
}

// IntentChanges は探しものの変更。nil の項目は変えない。
type IntentChanges struct {
	OriginalText     *string // 探しものの文章（本人とその探しものの交渉係にしか渡さない）
	Conditions       *IntentConditions
	MaxPrice         *uint32
	NegotiationStyle *NegotiationStyle
	Paused           *bool
}

// IntentRepository は探しものの読み書き。
type IntentRepository interface {
	// Create は保存して、マッチングの job を積む（1トランザクション）。
	Create(ctx context.Context, in Intent) (Intent, error)
	// Find は見つからなければ ErrNotFound（削除済みも含む）。
	Find(ctx context.Context, id uint64) (Intent, error)
	ListByUser(ctx context.Context, userID uint64) ([]Intent, error)
	// Update は変える。rematch なら job を積む。
	// 進行中の交渉は、変更に合わせて同じトランザクションで取り消す（組み合わせは閉じないので、判定し直して、もう一度交渉できる）:
	//   - 条件を変えた／探すのを止めた → すべて取り消す
	//   - 「これ以下なら買う」を下げた → まとまっていた交渉のうち、新しい金額を上回るものだけ取り消す（相談中のものは、次の1手から新しい金額で続く）
	Update(ctx context.Context, id uint64, ch IntentChanges, rematch bool) error
	// Delete は削除済みにし、進行中の交渉をすべて取り消す（相手の商品は、空いた枠でほかの相手を探す）。
	Delete(ctx context.Context, id uint64) error
	CountCreatedSince(ctx context.Context, userID uint64, since time.Time) (int, error)
}

// cleanText は前後の空白と制御文字（改行など）を取り除く。
func cleanText(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s))
}
