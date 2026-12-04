package domain

import (
	"context"
	"strings"
)

// Category は商品のカテゴリ。大分類 > 中分類 > 小分類 の木になっている（docs/カテゴリ.md）。
// 出品は子のない分類（Leaf）だけを選べる。探しものはどの段でも選べ、その下の出品すべてと組み合わせる。
type Category struct {
	ID       uint32
	ParentID *uint32
	Label    string   // この段の名前（例: 充電器）
	Path     []string // 大分類からの名前（例: 家電・スマホ・カメラ, スマホ周辺機器・充電器, 充電器）
	// Name は Path をつないだ名前（例: 家電・スマホ・カメラ > スマホ周辺機器・充電器 > 充電器）。一覧の中で重ならない。
	Name             string
	AttributeKeys    []string // 上の分類から引き継いだ項目を含む
	PromptLabelPhoto bool     // 型番ラベルの撮影を促すか
	Leaf             bool     // 子がない（出品で選べる）
}

// CategoryPathSep は Name の区切り。
const CategoryPathSep = " > "

// JoinCategoryPath は Path から Name を作る。
func JoinCategoryPath(path []string) string { return strings.Join(path, CategoryPathSep) }

// CategoryRepository は categories の読み取り。
type CategoryRepository interface {
	// List は、木を上から順に（同じ段は並び順で）返す。Name・Path・AttributeKeys・Leaf は組み立て済み。
	List(ctx context.Context) ([]Category, error)
}

// Leaves は、子のない分類だけ（出品で選べるもの）。
func Leaves(cats []Category) []Category {
	var out []Category
	for _, c := range cats {
		if c.Leaf {
			out = append(out, c)
		}
	}
	return out
}

// SelfAndAncestors は、その分類と、上の分類の ID（出品に合いそうな探しものの分類）。
func SelfAndAncestors(cats []Category, id uint32) []uint32 {
	byID := map[uint32]Category{}
	for _, c := range cats {
		byID[c.ID] = c
	}
	var out []uint32
	for cur, ok := byID[id]; ok; {
		out = append(out, cur.ID)
		if cur.ParentID == nil {
			break
		}
		cur, ok = byID[*cur.ParentID]
	}
	if len(out) == 0 {
		out = []uint32{id}
	}
	return out
}

// SelfAndDescendants は、その分類と、下の分類すべての ID（探しものに合いそうな出品の分類）。
func SelfAndDescendants(cats []Category, id uint32) []uint32 {
	children := map[uint32][]uint32{}
	for _, c := range cats {
		if c.ParentID != nil {
			children[*c.ParentID] = append(children[*c.ParentID], c.ID)
		}
	}
	out := []uint32{id}
	for i := 0; i < len(out); i++ {
		out = append(out, children[out[i]]...)
	}
	return out
}

// CommonAttributeKeys は、全カテゴリ共通の項目（商品の状態は Item.Condition で別に持つ）。
var CommonAttributeKeys = []string{"damage", "accessories"}

// AttributeLabels は、項目のキーの日本語名。プロンプトに使う（画面の表示名はフロントエンドの文言ファイル）。
var AttributeLabels = map[string]string{
	PSEMarkKey:         "PSEマーク",
	"brand":            "ブランド",
	"model":            "型番",
	"max_output_w":     "最大出力(W)",
	"ports":            "ポート数",
	"capacity_mah":     "容量(mAh)",
	"connection":       "接続方式",
	"noise_cancelling": "ノイズキャンセリング",
	"lens_included":    "レンズの有無",
	"sensor_size":      "センサーサイズ",
	"device_type":      "種類",
	"storage_gb":       "ストレージ容量(GB)",
	"capacity_l":       "容量(L)",
	"size":             "サイズ",
	"age":              "対象年齢",
	"author":           "著者・アーティスト",
	"platform":         "対応機種",
	"dimensions":       "大きさ",
	"color":            "色",
	"material":         "素材",
	"damage":           "傷や汚れ",
	"accessories":      "付属品",
}

// KeysOf は、カテゴリの項目と共通項目を合わせたキーの一覧。
func (c Category) KeysOf() []string {
	keys := append([]string{}, c.AttributeKeys...)
	return append(keys, CommonAttributeKeys...)
}

// Condition は商品の状態。
type Condition string

const (
	ConditionNew     Condition = "new"      // 新品・未使用
	ConditionLikeNew Condition = "like_new" // 未使用に近い
	ConditionGood    Condition = "good"     // 目立った傷や汚れなし
	ConditionFair    Condition = "fair"     // 少し傷や汚れあり
	ConditionPoor    Condition = "poor"     // 傷や汚れあり
	ConditionBad     Condition = "bad"      // 全体的に状態が悪い
)

// Conditions は、状態の一覧（良い順）と日本語名。
var Conditions = []struct {
	Value Condition
	Label string
}{
	{ConditionNew, "新品・未使用"},
	{ConditionLikeNew, "未使用に近い"},
	{ConditionGood, "目立った傷や汚れなし"},
	{ConditionFair, "少し傷や汚れあり"},
	{ConditionPoor, "傷や汚れあり"},
	{ConditionBad, "全体的に状態が悪い"},
}

// Valid は、決まった値かどうか。
func (c Condition) Valid() bool {
	for _, x := range Conditions {
		if x.Value == c {
			return true
		}
	}
	return false
}
