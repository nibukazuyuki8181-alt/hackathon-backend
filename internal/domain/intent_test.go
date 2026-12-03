package domain

import "testing"

func TestNormalizeIntent(t *testing.T) {
	raw := RawIntentConditions{
		CategoryName: "充電器・モバイルバッテリー",
		Required: []Criterion{
			{Key: "max_output_w", Op: OpGte, Value: "65"},
			{Key: "max_output_w", Op: OpGte, Value: "100"}, // 同じ条件の重複は捨てる
			{Key: "evil", Op: OpEq, Value: "x"},            // 知らない項目は捨てる
			{Key: "brand", Op: "like", Value: "Anker"},     // 知らない比べ方は捨てる
			{Key: "model", Op: OpEq, Value: "  "},          // 空の値は捨てる
			{Key: CustomKey, Label: "端子", Op: OpContains, Value: "USB-C"},
			{Key: CustomKey, Label: "", Op: OpLte, Value: "300"},      // 名前のない自由項目は捨てる
			{Key: CustomKey, Label: "重\nさ", Op: OpLte, Value: "300g"}, // 改行は消す
		},
		Preferred:        []Criterion{{Key: "brand", Op: OpEq, Value: "Anker"}},
		DesiredCondition: "great",
		Summary:          " 65W以上の充電器 ",
		BudgetYen:        7000,
	}
	p := NormalizeIntent(raw, testCategories)
	c := p.Conditions
	if c.CategoryID != 1 || len(c.Required) != 3 || c.Required[0].Value != "65" || len(c.Preferred) != 1 ||
		c.Required[1].Label != "端子" || c.Required[2].Label != "重さ" {
		t.Errorf("conditions = %+v", c)
	}
	if c.DesiredCondition != ConditionFair || c.Summary != "65W以上の充電器" {
		t.Errorf("cond/summary = %q %q", c.DesiredCondition, c.Summary)
	}
	if p.BudgetHint == nil || *p.BudgetHint != 7000 {
		t.Errorf("budget = %v", p.BudgetHint)
	}
	if NormalizeIntent(RawIntentConditions{CategoryName: "?", BudgetYen: 100}, testCategories).BudgetHint != nil {
		t.Error("too small budget should be ignored")
	}
	if !ValidIntentText("充電器") || ValidIntentText("  ") {
		t.Error("ValidIntentText")
	}
}
