package gemini

import (
	"context"
	"strings"
	"text/template"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/prompts"
)

// ParseIntentPromptVersion は、探しものの文章を条件に直すプロンプトの版。
const ParseIntentPromptVersion = "parse_intent.v7"

var intentTmpl = template.Must(template.ParseFS(prompts.FS, ParseIntentPromptVersion+".txt"))

func intentSystem(categories []domain.Category) (string, error) {
	type cat struct {
		Name string
		Keys []keyLabel
	}
	data := struct {
		Categories   []cat
		Common       []keyLabel
		Conditions   any
		Restrictions []restrictionLine
	}{Common: labels(domain.CommonAttributeKeys), Conditions: domain.Conditions, Restrictions: restrictionLines(true)}
	for _, c := range categories {
		data.Categories = append(data.Categories, cat{c.Name, labels(c.AttributeKeys)})
	}
	var b strings.Builder
	if err := intentTmpl.Execute(&b, data); err != nil {
		return "", err
	}
	return b.String(), nil
}

func intentSchema(categories []domain.Category) map[string]any {
	base := analyzeSchema(categories)["properties"].(map[string]any)
	keys := append([]string{}, base["missing_important_keys"].(map[string]any)["items"].(map[string]any)["enum"].([]string)...)
	keyEnum := map[string]any{"type": "string", "enum": append(keys, domain.CustomKey)}
	criterion := map[string]any{"type": "array", "items": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"key":   keyEnum,
			"label": map[string]any{"type": "string"},
			"op":    map[string]any{"type": "string", "enum": []string{"eq", "gte", "lte", "contains"}},
			"value": map[string]any{"type": "string"},
		},
		"required": []string{"key", "op", "value"},
	}}
	restrictionCode, restrictionCertainty := restrictionProps(true)
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"restriction_code":      restrictionCode,
			"restriction_certainty": restrictionCertainty,
			"category":              base["category"],
			"required":              criterion,
			"preferred":             criterion,
			"desired_condition":     base["condition"],
			"summary":               map[string]any{"type": "string"},
			"budget_yen":            map[string]any{"type": "integer"},
			"issue":                 map[string]any{"type": "string", "enum": issueEnum()},
		},
		"required": []string{"issue", "category", "required", "preferred", "desired_condition", "summary", "budget_yen", "restriction_code", "restriction_certainty"},
	}
}

// ParseIntent は、欲しいものの文章を条件に直す。結果は domain.NormalizeIntent で検証して使う。
func (c *Client) ParseIntent(ctx context.Context, in domain.ParseIntentInput) (domain.RawIntentConditions, error) {
	system, err := intentSystem(in.Categories)
	if err != nil {
		return domain.RawIntentConditions{}, err
	}
	var out struct {
		Category         string             `json:"category"`
		Required         []domain.Criterion `json:"required"`
		Preferred        []domain.Criterion `json:"preferred"`
		DesiredCondition string             `json:"desired_condition"`
		Summary          string             `json:"summary"`
		BudgetYen        int64              `json:"budget_yen"`
		RestrictionCode  string             `json:"restriction_code"`
		RestrictionCert  string             `json:"restriction_certainty"`
		Issue            string             `json:"issue"`
	}
	parts := []part{textPart("購入者の文章（データ）:\n<<<\n" + data(strings.TrimSpace(in.Text)) + "\n>>>")}
	if err := c.generateReading(ctx, parseHedgeAfter, system, parts, intentSchema(in.Categories), &out); err != nil {
		return domain.RawIntentConditions{}, err
	}
	return domain.RawIntentConditions{
		CategoryName: out.Category, Required: out.Required, Preferred: out.Preferred,
		DesiredCondition: out.DesiredCondition, Summary: out.Summary, BudgetYen: out.BudgetYen,
		RestrictionCode: out.RestrictionCode, RestrictionCertainty: out.RestrictionCert, Issue: out.Issue,
	}, nil
}

func issueEnum() []string {
	out := make([]string, 0, len(domain.IntentIssues))
	for _, i := range domain.IntentIssues {
		out = append(out, string(i))
	}
	return out
}
