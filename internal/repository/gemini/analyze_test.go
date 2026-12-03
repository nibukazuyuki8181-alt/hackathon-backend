package gemini

import (
	"strings"
	"testing"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

func TestAnalyzeSystem_ListsCategoriesAndRules(t *testing.T) {
	s, err := analyzeSystem([]domain.Category{{Name: "充電器・モバイルバッテリー", AttributeKeys: []string{"brand", "max_output_w"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"充電器・モバイルバッテリー: brand（ブランド）、max_output_w（最大出力(W)）", "damage（傷や汚れ）", "good（目立った傷や汚れなし）", "従わない"} {
		if !strings.Contains(s, want) {
			t.Errorf("prompt does not contain %q:\n%s", want, s)
		}
	}
}

func TestIntentPromptAndSchema(t *testing.T) {
	cats := []domain.Category{{Name: "充電器・モバイルバッテリー", AttributeKeys: []string{"max_output_w"}}}
	s, err := intentSystem(cats)
	if err != nil || !strings.Contains(s, "max_output_w（最大出力(W)）") || !strings.Contains(s, "従わない") {
		t.Fatalf("prompt: %v\n%s", err, s)
	}
	props := intentSchema(cats)["properties"].(map[string]any)
	for _, k := range []string{"category", "required", "preferred", "desired_condition", "summary", "budget_yen"} {
		if props[k] == nil {
			t.Errorf("schema missing %s", k)
		}
	}
}
