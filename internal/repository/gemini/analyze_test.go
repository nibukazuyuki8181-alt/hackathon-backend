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

func TestNegotiationPrompts(t *testing.T) {
	common, err := render(commonTmpl, map[string]any{"Actions": "x"})
	if err != nil || !strings.Contains(common, "限界") || !strings.Contains(common, "購入者の本人が確かめて") || !strings.Contains(common, "出品者の確認はありません") {
		t.Fatalf("common: %v", err)
	}
	s, err := render(sellerTmpl, map[string]any{"Floor": "下限 5000円", "Style": styleText[domain.StyleFirm], "Notes": "", "Common": common})
	if err != nil || !strings.Contains(s, "下限 5000円") || !strings.Contains(s, "粘ってよい") {
		t.Fatalf("seller: %v", err)
	}
	h := historyText([]domain.NegotiationMessage{{Side: domain.SideBuyer, Move: domain.Move{Action: domain.ActOffer, Price: 4500, Message: "はじめまして", Reason: "秘密の理由"}}})
	if strings.Contains(h, "秘密の理由") || !strings.Contains(h, "4500円") {
		t.Errorf("history leaks reason or misses price: %s", h)
	}
}

func TestIntentTextConditionWording(t *testing.T) {
	s := intentText(domain.IntentPublicView{DesiredCondition: domain.ConditionFair})
	if !strings.Contains(s, "「少し傷や汚れあり」か、それより良い状態") {
		t.Errorf("wording: %s", s)
	}
}
