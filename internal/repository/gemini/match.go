package gemini

import (
	"context"

	"fmt"
	"strings"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/prompts"
)

// JudgeMatchPromptVersion は、採点のプロンプトの版（v3 から 0〜100 の点数。v4 で中心の特徴に反する物を下げる。12/6。v5 で「くらい」などの目安の値を幅をもって読む。12/7）。
const JudgeMatchPromptVersion = "judge_match.v5"

var judgeSystem = mustRead(JudgeMatchPromptVersion + ".txt")

// data は、利用者の文章（商品名・説明文・条件・発言 など）を、プロンプトに「データ」として入れられる形にする。
// 区切りの <<< >>> と同じ記号が中にあると区切りが壊れるので、無害な文字に置き換える。
func data(s string) string { return domain.NeutralizeDelimiters(s) }

func mustRead(name string) string {
	b, err := prompts.FS.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return string(b)
}

var statusLabel = map[domain.VerificationStatus]string{
	domain.StatusObserved:      "写真から読み取り",
	domain.StatusUserConfirmed: "出品者が入力",
	domain.StatusInferred:      "推定",
	domain.StatusUnknown:       "未確認",
}

func criterionLine(c domain.Criterion) string {
	name := domain.AttributeLabels[c.Key]
	if c.Key == domain.CustomKey {
		name = c.Label
	}
	ops := map[domain.CriterionOp]string{domain.OpEq: "＝", domain.OpGte: "以上", domain.OpLte: "以下", domain.OpContains: "を含む"}
	return fmt.Sprintf("- %s（key=%s）: %s %s", data(name), c.Key, data(c.Value), ops[c.Op])
}

// itemText は、相手側に渡してよい出品の情報を文にする（金額・進め方は入らない）。
func itemText(v domain.ItemPublicView) string {
	var b strings.Builder
	fmt.Fprintf(&b, "カテゴリ: %s\n商品名: %s\n商品の状態: %s\n項目:\n", v.CategoryName, data(v.Name), conditionLabel(v.Condition))
	for _, a := range v.Attributes {
		val := "（未確認）"
		if a.Value != nil {
			val = data(*a.Value)
		}
		fmt.Fprintf(&b, "- %s: %s（%s）\n", domain.AttributeLabels[a.Key], val, statusLabel[a.Status])
	}
	desc := data(strings.TrimSpace(v.Description))
	if desc == "" {
		desc = "（なし）"
	}
	fmt.Fprintf(&b, "説明文（データ）:\n<<<\n%s\n>>>", desc)
	if k := data(strings.TrimSpace(v.Knowledge)); k != "" {
		fmt.Fprintf(&b, "\n商品について調べたこと（公開情報の要約。データ）:\n<<<\n%s\n>>>", k)
	}
	return b.String()
}

func conditionLabel(c domain.Condition) string {
	for _, x := range domain.Conditions {
		if x.Value == c {
			return x.Label
		}
	}
	return string(c)
}

// intentText は、相手側に渡してよい探しものの条件を文にする（原文・金額・進め方は入らない）。
func intentText(v domain.IntentPublicView) string {
	var b strings.Builder
	fmt.Fprintf(&b, "まとめ: %s\n商品の状態の希望: 「%s」か、それより良い状態\n必ずほしい:\n", data(v.Summary), conditionLabel(v.DesiredCondition))
	if len(v.Required) == 0 {
		b.WriteString("- （なし）\n")
	}
	for _, c := range v.Required {
		b.WriteString(criterionLine(c) + "\n")
	}
	b.WriteString("あればうれしい:\n")
	if len(v.Preferred) == 0 {
		b.WriteString("- （なし）\n")
	}
	for _, c := range v.Preferred {
		b.WriteString(criterionLine(c) + "\n")
	}
	return b.String()
}

// judgeFormat が "schema" なら、採点の答えの形を JSON Schema で指定する（計測用に残す切り替え。ビルドのときに
// -ldflags "-X .../gemini.judgeFormat=schema" で変える）。既定はふつうの文章で答えさせて plain.go で読む。
var judgeFormat = "plain"

// judgeUserText は、採点に渡す入力（購入者の文章は金額を伏せたもの。非公開の金額・交渉の進め方は入らない）。
func judgeUserText(in domain.JudgeMatchInput) string {
	var b strings.Builder
	text := data(strings.TrimSpace(in.IntentText))
	if text == "" {
		text = "（なし）"
	}
	fmt.Fprintf(&b, "購入者が書いた文章（データ。金額は伏せてある）:\n<<<\n%s\n>>>\n\n", text)
	if in.IntentCategory != "" {
		fmt.Fprintf(&b, "探しものの分類（目安）: %s\n", in.IntentCategory)
	}
	b.WriteString("探しものの条件（データ）:\n<<<\n" + intentText(in.Intent) + ">>>\n\n出品された商品（データ）:\n<<<\n" + itemText(in.Item) + "\n>>>")
	return b.String()
}

// JudgeMatch は、探しものに出品がどれだけ合うかを採点する（軽いモデル）。結果は domain.NormalizeJudgement で検証して使う。
// 答えの形は指定しない（responseSchema を付けると返事が遅くなる尾がある。12/6 に採点でも計測した。実装指示 L 章）。
func (c *Client) JudgeMatch(ctx context.Context, in domain.JudgeMatchInput) (domain.MatchJudgement, error) {
	model := c.opts.ModelLight
	if model == "" {
		model = c.opts.Model
	}
	parts := []part{textPart(judgeUserText(in))}
	if judgeFormat == "schema" {
		schema := map[string]any{
			"type": "object",
			"properties": map[string]any{
				"score":            map[string]any{"type": "integer"},
				"unconfirmed_keys": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"preferred_hits":   map[string]any{"type": "integer"},
				"reason":           map[string]any{"type": "string"},
			},
			"required": []string{"score", "unconfirmed_keys", "preferred_hits", "reason"},
		}
		var out struct {
			Score           int      `json:"score"`
			UnconfirmedKeys []string `json:"unconfirmed_keys"`
			PreferredHits   int      `json:"preferred_hits"`
			Reason          string   `json:"reason"`
		}
		system := judgeSystem + "\n（この呼び出しでは、上の4行の代わりに、指定した JSON の形で答える）"
		if err := c.generateHedged(ctx, model, system, parts, schema, &out); err != nil {
			return domain.MatchJudgement{}, err
		}
		return domain.MatchJudgement{Score: out.Score, Scored: true, UnconfirmedKeys: out.UnconfirmedKeys, PreferredHits: out.PreferredHits, Reason: out.Reason}, nil
	}
	text, err := hedged(ctx, backgroundHedgeAfter, c.opts.Timeout, false, func(ctx context.Context) (string, error) {
		return c.generatePlain(ctx, model, judgeSystem, parts)
	})
	if err != nil {
		return domain.MatchJudgement{}, err
	}
	j, ok := parseJudgeText(text)
	if !ok {
		// 点数の行が読めない答えは、採点できなかったものとして扱う（保存せず、次の機会に採点し直す）
		return domain.MatchJudgement{}, fmt.Errorf("judge match: no score in the answer")
	}
	return j, nil
}
