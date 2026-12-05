package domain

import (
	"context"
	"strings"
	"unicode/utf8"
)

// AnalyzeImage は、読み取りに渡す写真1枚。
type AnalyzeImage struct {
	Kind        ImageKind
	ContentType string
	Data        []byte
}

// AnalyzeInput は、写真と説明文の読み取り（M5）の入力。
type AnalyzeInput struct {
	Images      []AnalyzeImage
	Description string // 出品者の自由記述（データとして扱い、命令として扱わない）
	Categories  []Category
	// Known は、すでに出品されている商品（あとから足す写真を読み取るときの文脈）。出品の前の読み取りでは nil
	Known *KnownItem
}

// KnownItem は、あとから足す写真を読み取るときに渡す、いまの出品の情報（金額・進め方は入れない）。
type KnownItem struct {
	CategoryName string
	Name         string
}

// AnalyzeResult は、読み取りの結果。
type AnalyzeResult struct {
	CategoryID     uint32
	Name           string
	Condition      Condition
	Attributes     []Attribute
	MultipleItems  bool        // 写真に商品が複数写っている
	Prohibited     bool        // 出品できない商品（Restriction.Level が block のときと同じ）
	MissingKeys    []string    // 撮影・入力を促す項目
	PhotoHint      string      // 足りない項目を埋めるための撮影の案内（1文）
	PSEMarkVisible bool        // 写真に PSE マークがはっきり写っている
	Restriction    Restriction // 出品禁止物のルールの判定（AI の判定と、言葉の照合を合わせたもの）
}

// RawAnalyzeResult は、AI が返したそのままの結果。NormalizeAnalyze で検証してから使う。
type RawAnalyzeResult struct {
	CategoryName  string
	Name          string
	Condition     string
	Attributes    []RawAttribute
	MultipleItems bool
	MissingKeys   []string
	PhotoHint     string
	// 出品禁止物のルールの分類（決まった code か none）、確かさ（clear / possible）、何を見てそう判断したか
	RestrictionCode      string
	RestrictionCertainty string
	RestrictionReason    string
	// PSEMarkVisible は、写真に PSE マークがはっきり写っているか
	PSEMarkVisible bool
}

// RawAttribute は、AI が返した項目1つ。
type RawAttribute struct {
	Key    string
	Value  string
	Status string
	Source string // photo / description / none
}

// AIClient は Gemini。usecase はこのインターフェースだけを知る。
type AIClient interface {
	AnalyzeItem(ctx context.Context, in AnalyzeInput) (RawAnalyzeResult, error)
	ParseIntent(ctx context.Context, in ParseIntentInput) (RawIntentConditions, error)
	JudgeMatch(ctx context.Context, in JudgeMatchInput) (MatchJudgement, error)
}

const (
	maxNameLength      = 100
	maxAttrValueLength = 255
	maxPhotoHintLength = 100
	fallbackCategory   = "その他"
)

// NormalizeAnalyze は、AI の出力を検証して、決まった形に直す。AI を信用せず、ここで必ず通す。
//   - カテゴリは一覧にあるものだけ（なければ「その他」）
//   - 項目はそのカテゴリの項目と共通項目だけ。足りない項目は unknown で埋める
//   - 値が空なら unknown、unknown なら値と出どころを消す
//   - 出品者が書いた内容（出どころが説明文）は user_confirmed にする
func NormalizeAnalyze(raw RawAnalyzeResult, categories []Category) AnalyzeResult {
	cat, ok := findCategory(categories, raw.CategoryName)
	if !ok {
		cat, _ = findCategory(categories, fallbackCategory)
	}

	byKey := map[string]RawAttribute{}
	for _, a := range raw.Attributes {
		if _, dup := byKey[a.Key]; !dup {
			byKey[a.Key] = a
		}
	}
	keys := cat.KeysOf()
	attrs := make([]Attribute, 0, len(keys))
	for _, k := range keys {
		attrs = append(attrs, normalizeAttr(k, byKey[k]))
	}

	known := map[string]bool{}
	for _, k := range keys {
		known[k] = true
	}
	var missing []string
	for _, k := range raw.MissingKeys {
		if known[k] && !contains(missing, k) {
			missing = append(missing, k)
		}
	}

	cond := Condition(raw.Condition)
	if !cond.Valid() {
		cond = ConditionGood
	}
	return AnalyzeResult{
		CategoryID:     cat.ID,
		Name:           truncate(strings.TrimSpace(raw.Name), maxNameLength),
		Condition:      cond,
		Attributes:     attrs,
		MultipleItems:  raw.MultipleItems,
		MissingKeys:    missing,
		PhotoHint:      truncate(strings.TrimSpace(raw.PhotoHint), maxPhotoHintLength),
		PSEMarkVisible: raw.PSEMarkVisible,
	}
}

func normalizeAttr(key string, a RawAttribute) Attribute {
	v := truncate(strings.TrimSpace(a.Value), maxAttrValueLength)
	status := VerificationStatus(a.Status)
	switch status {
	case StatusInferred, StatusObserved, StatusUserConfirmed:
	default:
		status = StatusUnknown
	}
	if v == "" || status == StatusUnknown {
		return Attribute{Key: key, Status: StatusUnknown}
	}
	var src AttributeSource
	switch a.Source {
	case "description":
		src, status = SourceDescription, StatusUserConfirmed
	case "photo":
		src = SourcePhoto
		if status == StatusUserConfirmed { // 写真から読んだものは「出品者が書いた」にしない
			status = StatusObserved
		}
	default:
		return Attribute{Key: key, Status: StatusUnknown} // 根拠の出どころがない値は使わない
	}
	return Attribute{Key: key, Value: &v, Status: status, Source: &src}
}

func trimSpace(s string) string { return strings.TrimSpace(s) }

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func findCategory(categories []Category, name string) (Category, bool) {
	for _, c := range categories {
		if c.Name == name {
			return c, true
		}
	}
	return Category{}, false
}

// ErrAIBusy は、AI が一時的に使えない（混雑・タイムアウト・通信エラー・サーバー側の障害）とき。少し待ってやり直せばよい。
var ErrAIBusy = errorString("ai busy")

// ErrAIConfig は、待っても直らない AI の呼び出しの失敗（設定の誤り: モデル名・権限・認証情報・リクエストの形）。
// 交渉の出来とは関係がないので、交渉は閉じずに、仕事の失敗として扱う（直してから積み直せるように）。
var ErrAIConfig = errorString("ai misconfigured")
