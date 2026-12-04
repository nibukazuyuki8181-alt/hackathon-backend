package gemini

import (
	"context"
	"fmt"
	"strings"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// ResearchPromptVersion は、下調べのプロンプトの版。
const ResearchPromptVersion = "research_item.v1"

var researchSystem = mustRead(ResearchPromptVersion + ".txt")

// ResearchItem は、商品が特定できるときに Google 検索で調べて要約する（特定できなければ UNKNOWN）。
func (c *Client) ResearchItem(ctx context.Context, in domain.ResearchInput) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "カテゴリ: %s\n商品名: %s\n項目:\n", in.CategoryName, data(in.Name))
	for _, a := range in.Attributes {
		if a.Value != nil && *a.Value != "" {
			fmt.Fprintf(&b, "- %s: %s\n", domain.AttributeLabels[a.Key], data(*a.Value))
		}
	}
	desc := data(strings.TrimSpace(domain.MaskMoney(in.Description)))
	if desc == "" {
		desc = "（なし）"
	}
	fmt.Fprintf(&b, "出品者の説明文（データ）:\n<<<\n%s\n>>>", desc)
	return c.generateText(ctx, c.opts.Model, researchSystem, "出品された商品（データ）:\n<<<\n"+b.String()+"\n>>>", c.opts.ResearchSearch)
}
