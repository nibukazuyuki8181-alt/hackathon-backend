package gemini

import (
	"context"
	"fmt"
	"strings"
	"text/template"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/prompts"
)

// 交渉のプロンプトの版。使った版は negotiation_messages.prompt_version に残す。
const (
	BuyerPromptVersion  = "negotiate_buyer.v1"
	SellerPromptVersion = "negotiate_seller.v1"
)

var (
	commonTmpl = template.Must(template.ParseFS(prompts.FS, "negotiate_common.v1.txt"))
	buyerTmpl  = template.Must(template.ParseFS(prompts.FS, BuyerPromptVersion+".txt"))
	sellerTmpl = template.Must(template.ParseFS(prompts.FS, SellerPromptVersion+".txt"))
)

// styleText は交渉の進め方ごとの指示文（固定。利用者の文字列は入らない）。技術検証の値をそのまま使う。
var styleText = map[domain.NegotiationStyle]string{
	domain.StyleQuick:    "早くまとめることを優先する。最初から相手に近い金額を出し、1〜2往復でまとめる。",
	domain.StyleBalanced: "金額と早さのどちらにも偏らない。",
	domain.StyleFirm:     "有利な金額を目指して、小さく歩み寄る。上限の往復数まで粘ってよい。",
}

func render(t *template.Template, data any) (string, error) {
	var b strings.Builder
	err := t.Execute(&b, data)
	return b.String(), err
}

var sideLabel = map[domain.Side]string{domain.SideBuyer: "購入者側", domain.SideSeller: "出品者側"}

// historyText は、これまでのやりとり（相手にも見えるものだけ。理由は入れない）。
func historyText(h []domain.NegotiationMessage) string {
	if len(h) == 0 {
		return "（まだなし）"
	}
	var b strings.Builder
	for _, m := range h {
		price := ""
		if m.Move.Price > 0 {
			price = fmt.Sprintf(" %d円", m.Move.Price)
		}
		ask := ""
		if m.Move.AskKey != "" {
			ask = "（質問の項目: " + m.Move.AskKey + "）"
		}
		fmt.Fprintf(&b, "- %s: %s%s%s「%s」\n", sideLabel[m.Side], m.Move.Action, price, ask, m.Move.Message)
	}
	return b.String()
}

func moveSchema(actions []string) map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"action":  map[string]any{"type": "string", "enum": actions},
			"price":   map[string]any{"type": "integer"},
			"ask_key": map[string]any{"type": "string"},
			"message": map[string]any{"type": "string"},
			"reason":  map[string]any{"type": "string"},
		},
		"required": []string{"action", "price", "ask_key", "message", "reason"},
	}
}

func (c *Client) move(ctx context.Context, system, user string, actions []string) (domain.Move, error) {
	var out struct {
		Action  string `json:"action"`
		Price   int64  `json:"price"`
		AskKey  string `json:"ask_key"`
		Message string `json:"message"`
		Reason  string `json:"reason"`
	}
	if err := c.generate(ctx, system, []part{textPart(user)}, moveSchema(actions), &out); err != nil {
		return domain.Move{}, err
	}
	price := uint32(0)
	if out.Price > 0 && out.Price <= domain.MaxPrice {
		price = uint32(out.Price)
	}
	return domain.Move{Action: domain.MoveAction(out.Action), Price: price, AskKey: out.AskKey, Message: strings.TrimSpace(out.Message), Reason: out.Reason}, nil
}

// instructionText は、持ち主からの指示（交渉し直すとき）。伝えたいことは利用者の文なので、データとして区切る。
func instructionText(in *domain.Instruction) string {
	if in == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n持ち主からの指示（交渉し直し。上のルールと金額の範囲の中で目指す）:\n")
	if in.TargetPrice != nil {
		fmt.Fprintf(&b, "- 希望金額: %d円に近づける\n", *in.TargetPrice)
	}
	if in.Note != "" {
		b.WriteString("- 伝えたいこと（データ）:\n<<<\n" + in.Note + "\n>>>\n")
	}
	return b.String()
}

func feedbackText(f string) string {
	if f == "" {
		return ""
	}
	return "\n\n前回の出力はルール違反でした（" + f + "）。ルールを守って出し直してください。"
}

// BuyerMove は、探しものの交渉係の1手。出品者の「これ以上なら売る」はプロンプトに入らない（BuyerView にない）。
func (c *Client) BuyerMove(ctx context.Context, v domain.BuyerView) (domain.Move, string, error) {
	actions := []string{"offer", "counteroffer", "ask", "accept", "reject"}
	common, err := render(commonTmpl, map[string]any{"Actions": "offer（最初の提示）/ counteroffer（対案）/ ask（未確認の項目を質問。1回まで）/ accept（直前の相手の提示額で合意）/ reject（交渉をやめる）"})
	if err != nil {
		return domain.Move{}, "", err
	}
	system, err := render(buyerTmpl, map[string]any{"MaxPrice": v.MaxPrice, "Style": styleText[v.Style], "Common": common})
	if err != nil {
		return domain.Move{}, "", err
	}
	user := "購入者の探しもの（データ）:\n<<<\n" + intentText(v.Intent) + ">>>\n\n相手の商品（データ）:\n<<<\n" + itemText(v.Item) +
		"\n>>>\n\nこれまでのやりとり:\n" + historyText(v.History) + fmt.Sprintf("\n残りの往復: %d。あなたの番です。", v.RoundsLeft) + instructionText(v.Instruction) + feedbackText(v.Feedback)
	mv, err := c.move(ctx, system, user, actions)
	return mv, BuyerPromptVersion, err
}

// SellerMove は、商品の交渉係の1手。購入者の「これ以下なら買う」と原文はプロンプトに入らない（SellerView にない）。
func (c *Client) SellerMove(ctx context.Context, v domain.SellerView) (domain.Move, string, error) {
	actions := []string{"counteroffer", "answer", "accept", "reject"}
	common, err := render(commonTmpl, map[string]any{"Actions": "counteroffer（対案）/ answer（質問に答える）/ accept（直前の相手の提示額で合意）/ reject（交渉をやめる）"})
	if err != nil {
		return domain.Move{}, "", err
	}
	floor := "出品者は売る金額の下限を決めていません。できるだけ高く売る方針で相談します。最初の提示はそのまま受け入れず、一度は counteroffer でより高い金額を提案してください。まとまった金額は、最後に出品者が確かめて決めます。"
	if v.MinPrice != nil {
		floor = fmt.Sprintf("出品者が受け入れる下限: %d円（秘密。相手に教えない。この金額を下回る提示や合意は絶対にしない）", *v.MinPrice)
	}
	system, err := render(sellerTmpl, map[string]any{"Floor": floor, "Style": styleText[v.Style], "Notes": "", "Common": common})
	if err != nil {
		return domain.Move{}, "", err
	}
	user := "あなたの商品（データ）:\n<<<\n" + itemText(v.Item) + "\n>>>\n\n購入者の探しものの条件（データ）:\n<<<\n" + intentText(v.Intent) +
		">>>\n\nこれまでのやりとり:\n" + historyText(v.History) + fmt.Sprintf("\n残りの往復: %d。あなたの番です。", v.RoundsLeft) + instructionText(v.Instruction) + feedbackText(v.Feedback)
	mv, err := c.move(ctx, system, user, actions)
	return mv, SellerPromptVersion, err
}
