package domain

import "context"

// Category は商品のカテゴリ。項目（AttributeKeys）はカテゴリごとに決まっている。
type Category struct {
	ID               uint32
	Name             string
	AttributeKeys    []string
	PromptLabelPhoto bool // 型番ラベルの撮影を促すか
}

// CategoryRepository は categories の読み取り。
type CategoryRepository interface {
	List(ctx context.Context) ([]Category, error)
}

// CommonAttributeKeys は、全カテゴリ共通の項目（商品の状態は Item.Condition で別に持つ）。
var CommonAttributeKeys = []string{"damage", "accessories"}

// AttributeLabels は、項目のキーの日本語名。プロンプトに使う（画面の表示名はフロントエンドの文言ファイル）。
var AttributeLabels = map[string]string{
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
	ConditionFair    Condition = "fair"     // やや傷や汚れあり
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
	{ConditionFair, "やや傷や汚れあり"},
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
