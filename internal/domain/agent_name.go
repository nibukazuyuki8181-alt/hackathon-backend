package domain

import (
	"math/rand/v2"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxAgentNameLength は、エージェントの名前の最大の文字数。
const MaxAgentNameLength = 12

// DefaultAgentNames は、出品のときに自動で付ける名前の候補。
var DefaultAgentNames = []string{"ソラ", "コハク", "ミント", "ハル", "ルリ", "ツムギ", "アオ", "モモ", "ナギ", "コトリ", "シロ", "ヒナタ"}

// RandomAgentName は、候補から1つ選ぶ。
func RandomAgentName() string {
	return DefaultAgentNames[rand.IntN(len(DefaultAgentNames))]
}

// NormalizeAgentName は、エージェントの名前を検証して整える。
// 名前は持ち主の画面にだけ出し、Gemini のプロンプトには入れない（利用者の文字列を命令として扱わせないため）。
func NormalizeAgentName(name string) (string, error) {
	name = strings.TrimSpace(name)
	errBad := NewError(KindBadRequest, "invalid_agent_name", "名前は12文字以内で、改行やURLを含めずに入力してください")
	if name == "" || utf8.RuneCountInString(name) > MaxAgentNameLength {
		return "", errBad
	}
	lower := strings.ToLower(name)
	if strings.Contains(lower, "http") || strings.Contains(lower, "www.") || strings.Contains(lower, "://") {
		return "", errBad
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", errBad
		}
	}
	return name, nil
}
