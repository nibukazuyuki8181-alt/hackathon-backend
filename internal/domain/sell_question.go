package domain

import "strings"

// RequiredSellKeys は、出品に必ず要る項目（写真から読めたか、出品者が答えたもの）。
// 傷や汚れは、買い手がいちばん気にするので、分からないままでは出品できない。
var RequiredSellKeys = []string{"damage"}

// MissingRequired は、出品に必ず要る項目のうち、値が入っていないもののキー（RequiredSellKeys の順）。
// 写真から読んだ値（推測を含む）も、出品者が書いた値も「入っている」とみなす。
func MissingRequired(attrs []Attribute) []string {
	var out []string
	for _, k := range RequiredSellKeys {
		if !hasValue(attrs, k) {
			out = append(out, k)
		}
	}
	return out
}

func hasValue(attrs []Attribute, key string) bool {
	for _, a := range attrs {
		if a.Key == key {
			return a.Status != StatusUnknown && a.Value != nil && strings.TrimSpace(*a.Value) != ""
		}
	}
	return false
}

// AttributeChoice は、出品の対話で、押すだけで答えられる選択肢1つ。
// Value はそのまま項目の値になる。Condition は、選んだときに合わせる商品の状態（傷や汚れのときだけ。ほかは空）。
type AttributeChoice struct {
	Value     string
	Condition Condition
}

// conditionLabel は、商品の状態の日本語名。
func conditionLabel(c Condition) string {
	for _, x := range Conditions {
		if x.Value == c {
			return x.Label
		}
	}
	return string(c)
}

// AttributeChoices は、その項目に、こちらから出せる選択肢（答えが決まった形のものだけ）。なければ nil（自由に書いてもらう）。
// AI には作らせず、ここで決める。傷や汚れは、商品の状態の名前と同じ言葉にして、選ぶと状態もそろうようにする。
func AttributeChoices(key string) []AttributeChoice {
	switch key {
	case "damage":
		out := make([]AttributeChoice, 0, 3)
		for _, c := range []Condition{ConditionGood, ConditionFair, ConditionPoor} {
			out = append(out, AttributeChoice{Value: conditionLabel(c), Condition: c})
		}
		return out
	case "accessories":
		return plainChoices("なし（本体のみ）", "箱あり", "箱・説明書あり", "箱・説明書・ケーブルなど一式あり")
	case "connection":
		return plainChoices("ワイヤレス（Bluetooth）", "有線")
	case "noise_cancelling":
		return plainChoices("あり", "なし")
	case "lens_included":
		return plainChoices("レンズあり", "レンズなし（ボディのみ）")
	case "sensor_size":
		return plainChoices("フルサイズ", "APS-C", "マイクロフォーサーズ", "1インチ")
	case PSEMarkKey:
		return plainChoices("あり", "なし")
	}
	return nil
}

func plainChoices(values ...string) []AttributeChoice {
	out := make([]AttributeChoice, 0, len(values))
	for _, v := range values {
		out = append(out, AttributeChoice{Value: v})
	}
	return out
}

// SellQuestion は、出品の対話で出品者に聞く項目1つ。
type SellQuestion struct {
	Key      string
	Required bool              // 答えないと出品できない
	Choices  []AttributeChoice // 押すだけで答えられる選択肢（ないときは自由に書いてもらう）
}

// MaxSellQuestions は、読み取りのあとに聞く項目の数の上限（必ず要る項目は数えない）。多すぎると出品が面倒になる。
const MaxSellQuestions = 3

// SellQuestions は、読み取りの結果から、出品の対話で聞く項目を決める（聞く順）。
//   - 必ず要る項目（傷や汚れ）で、値が入っていないもの
//   - 付属品が分からないとき
//   - AI が「撮影・入力を促す」とした項目（missing）のうち、まだ値がなく、その商品の項目にあるもの
//
// 必ず要る項目のほかは MaxSellQuestions 件まで。
func SellQuestions(attrs []Attribute, missing []string) []SellQuestion {
	known := map[string]bool{}
	for _, a := range attrs {
		known[a.Key] = true
	}
	var out []SellQuestion
	asked := map[string]bool{}
	add := func(k string, required bool) {
		asked[k] = true
		out = append(out, SellQuestion{Key: k, Required: required, Choices: AttributeChoices(k)})
	}
	for _, k := range MissingRequired(attrs) {
		add(k, true)
	}
	optional := append([]string{"accessories"}, missing...)
	n := 0
	for _, k := range optional {
		if n >= MaxSellQuestions {
			break
		}
		if asked[k] || !known[k] || hasValue(attrs, k) {
			continue
		}
		add(k, false)
		n++
	}
	return out
}
