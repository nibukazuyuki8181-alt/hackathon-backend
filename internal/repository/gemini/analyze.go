package gemini

import (
	"context"
	"fmt"
	"strings"
	"text/template"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/prompts"
)

// AnalyzePromptVersion は、読み取りのプロンプトの版。
const AnalyzePromptVersion = "analyze_item.v1"

var analyzeTmpl = template.Must(template.ParseFS(prompts.FS, AnalyzePromptVersion+".txt"))

type keyLabel struct{ Key, Label string }

func labels(keys []string) []keyLabel {
	out := make([]keyLabel, len(keys))
	for i, k := range keys {
		out[i] = keyLabel{k, domain.AttributeLabels[k]}
	}
	return out
}

func analyzeSystem(categories []domain.Category) (string, error) {
	type cat struct {
		Name string
		Keys []keyLabel
	}
	data := struct {
		Categories []cat
		Common     []keyLabel
		Conditions any
	}{Common: labels(domain.CommonAttributeKeys), Conditions: domain.Conditions}
	for _, c := range categories {
		data.Categories = append(data.Categories, cat{c.Name, labels(c.AttributeKeys)})
	}
	var b strings.Builder
	if err := analyzeTmpl.Execute(&b, data); err != nil {
		return "", err
	}
	return b.String(), nil
}

func analyzeSchema(categories []domain.Category) map[string]any {
	var names []string
	keySet := map[string]bool{}
	for _, c := range categories {
		names = append(names, c.Name)
		for _, k := range c.KeysOf() {
			keySet[k] = true
		}
	}
	var keys []string
	for k := range domain.AttributeLabels {
		if keySet[k] {
			keys = append(keys, k)
		}
	}
	var conds []string
	for _, c := range domain.Conditions {
		conds = append(conds, string(c.Value))
	}
	str := map[string]any{"type": "string"}
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"category": map[string]any{"type": "string", "enum": names},
			"name":     str,
			"attributes": map[string]any{"type": "array", "items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"key":      map[string]any{"type": "string", "enum": keys},
					"value":    str,
					"status":   map[string]any{"type": "string", "enum": []string{"unknown", "inferred", "observed", "user_confirmed"}},
					"source":   map[string]any{"type": "string", "enum": []string{"photo", "description", "none"}},
					"evidence": str,
				},
				"required": []string{"key", "value", "status", "source"},
			}},
			"condition":              map[string]any{"type": "string", "enum": conds},
			"multiple_items":         map[string]any{"type": "boolean"},
			"prohibited":             map[string]any{"type": "boolean"},
			"missing_important_keys": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": keys}},
			"photo_hint":             str,
		},
		"required": []string{"category", "name", "attributes", "condition", "multiple_items", "prohibited", "missing_important_keys", "photo_hint"},
	}
}

var kindLabel = map[domain.ImageKind]string{
	domain.ImageMain:      "本体の写真",
	domain.ImageLabel:     "型番ラベルの写真",
	domain.ImageDamage:    "傷や汚れの写真",
	domain.ImageAccessory: "付属品の写真",
}

// AnalyzeItem は、写真と説明文から商品の項目を読み取る。結果は domain.NormalizeAnalyze で検証して使う。
func (c *Client) AnalyzeItem(ctx context.Context, in domain.AnalyzeInput) (domain.RawAnalyzeResult, error) {
	system, err := analyzeSystem(in.Categories)
	if err != nil {
		return domain.RawAnalyzeResult{}, err
	}
	var parts []part
	for i, img := range in.Images {
		parts = append(parts, textPart(fmt.Sprintf("写真%d（%s）:", i+1, kindLabel[img.Kind])), inlinePart(img.ContentType, img.Data))
	}
	desc := data(strings.TrimSpace(in.Description))
	if desc == "" {
		desc = "（なし）"
	}
	parts = append(parts, textPart("出品者の説明文（データ）:\n<<<\n"+desc+"\n>>>"))

	var out struct {
		Category   string `json:"category"`
		Name       string `json:"name"`
		Attributes []struct {
			Key    string `json:"key"`
			Value  string `json:"value"`
			Status string `json:"status"`
			Source string `json:"source"`
		} `json:"attributes"`
		Condition     string   `json:"condition"`
		MultipleItems bool     `json:"multiple_items"`
		Prohibited    bool     `json:"prohibited"`
		MissingKeys   []string `json:"missing_important_keys"`
		PhotoHint     string   `json:"photo_hint"`
	}
	if err := c.generate(ctx, system, parts, analyzeSchema(in.Categories), &out); err != nil {
		return domain.RawAnalyzeResult{}, err
	}
	raw := domain.RawAnalyzeResult{
		CategoryName: out.Category, Name: out.Name, Condition: out.Condition,
		MultipleItems: out.MultipleItems, Prohibited: out.Prohibited, MissingKeys: out.MissingKeys, PhotoHint: out.PhotoHint,
	}
	for _, a := range out.Attributes {
		raw.Attributes = append(raw.Attributes, domain.RawAttribute{Key: a.Key, Value: a.Value, Status: a.Status, Source: a.Source})
	}
	return raw, nil
}
