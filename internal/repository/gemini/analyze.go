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
const AnalyzePromptVersion = "analyze_item.v4"

var analyzeTmpl = template.Must(template.ParseFS(prompts.FS, AnalyzePromptVersion+".txt"))

type keyLabel struct{ Key, Label string }

func labels(keys []string) []keyLabel {
	out := make([]keyLabel, len(keys))
	for i, k := range keys {
		out[i] = keyLabel{k, domain.AttributeLabels[k]}
	}
	return out
}

// restrictionLine は、プロンプトに入れる分類1つ（code・段階・名前・例）。
type restrictionLine struct{ Code, Level, Label, Examples string }

// restrictionLines は、Gemini に選ばせる分類の一覧（言葉の照合だけの分類は入れない。forIntent なら出品だけの分類も外す）。
func restrictionLines(forIntent bool) []restrictionLine {
	var out []restrictionLine
	for _, code := range domain.AIRestrictionCodes(forIntent) {
		d, ok := domain.FindRestriction(domain.RestrictionCode(code))
		if !ok {
			continue // none
		}
		out = append(out, restrictionLine{string(d.Code), string(d.Level), d.Label, strings.Join(d.Examples, "、")})
	}
	return out
}

// restrictionProps は、出力の JSON Schema に足す項目（分類は enum で、決まったものからしか選べない）。
func restrictionProps(forIntent bool) (code, certainty map[string]any) {
	return map[string]any{"type": "string", "enum": domain.AIRestrictionCodes(forIntent)},
		map[string]any{"type": "string", "enum": []string{domain.CertaintyClear, domain.CertaintyPossible}}
}

func analyzeSystem(categories []domain.Category) (string, error) {
	type cat struct {
		Name string
		Keys []keyLabel
	}
	data := struct {
		Categories   []cat
		Common       []keyLabel
		Conditions   any
		Restrictions []restrictionLine
	}{Common: labels(domain.CommonAttributeKeys), Conditions: domain.Conditions, Restrictions: restrictionLines(false)}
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
	restrictionCode, restrictionCertainty := restrictionProps(false)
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
			"restriction_code":       restrictionCode,
			"restriction_certainty":  restrictionCertainty,
			"restriction_reason":     str,
			"missing_important_keys": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": keys}},
			"photo_hint":             str,
			"pse_mark_visible":       map[string]any{"type": "boolean"},
			// 買う人に向けた説明文の下書き（読み取りと同じ1回の呼び出しで作る）
			"description": str,
		},
		"required": []string{"category", "name", "attributes", "condition", "multiple_items", "restriction_code", "restriction_certainty", "restriction_reason", "missing_important_keys", "photo_hint", "pse_mark_visible", "description"},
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
	if k := in.Known; k != nil {
		// あとから足す写真の読み取り: すでに出品されている商品を、文脈として渡す（商品名は出品者の文なので、データとして区切る）
		parts = append(parts, textPart("すでに出品されている商品（データ）:\n<<<\nカテゴリ: "+k.CategoryName+"\n商品名: "+data(k.Name)+"\n>>>\n上の写真は、この商品にあとから足す写真です。"))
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
		Condition            string   `json:"condition"`
		MultipleItems        bool     `json:"multiple_items"`
		RestrictionCode      string   `json:"restriction_code"`
		RestrictionCertainty string   `json:"restriction_certainty"`
		RestrictionReason    string   `json:"restriction_reason"`
		MissingKeys          []string `json:"missing_important_keys"`
		PhotoHint            string   `json:"photo_hint"`
		PSEMarkVisible       bool     `json:"pse_mark_visible"`
		Description          string   `json:"description"`
	}
	if err := c.generateReading(ctx, analyzeHedgeAfter, system, parts, analyzeSchema(in.Categories), &out); err != nil {
		return domain.RawAnalyzeResult{}, err
	}
	raw := domain.RawAnalyzeResult{
		CategoryName: out.Category, Name: out.Name, Condition: out.Condition,
		MultipleItems: out.MultipleItems, MissingKeys: out.MissingKeys, PhotoHint: out.PhotoHint, PSEMarkVisible: out.PSEMarkVisible,
		RestrictionCode: out.RestrictionCode, RestrictionCertainty: out.RestrictionCertainty, RestrictionReason: out.RestrictionReason,
		Description: out.Description,
	}
	for _, a := range out.Attributes {
		raw.Attributes = append(raw.Attributes, domain.RawAttribute{Key: a.Key, Value: a.Value, Status: a.Status, Source: a.Source})
	}
	return raw, nil
}
