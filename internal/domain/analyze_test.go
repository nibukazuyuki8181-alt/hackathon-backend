package domain

import "testing"

var testCategories = []Category{
	{ID: 1, Name: "充電器・モバイルバッテリー", AttributeKeys: []string{"brand", "model", "max_output_w"}},
	{ID: 7, Name: "その他", AttributeKeys: []string{"brand", "color"}},
}

func attr(r AnalyzeResult, key string) Attribute {
	for _, a := range r.Attributes {
		if a.Key == key {
			return a
		}
	}
	return Attribute{Key: "missing"}
}

func TestNormalizeAnalyze(t *testing.T) {
	raw := RawAnalyzeResult{
		CategoryName: "充電器・モバイルバッテリー",
		Name:         " Anker 733 ",
		Condition:    "good",
		Attributes: []RawAttribute{
			{Key: "brand", Value: "Anker", Status: "observed", Source: "photo"},
			{Key: "model", Value: "", Status: "observed", Source: "photo"},                // 値が空 → unknown
			{Key: "max_output_w", Value: "65", Status: "user_confirmed", Source: "photo"}, // 写真なのに user_confirmed → observed
			{Key: "accessories", Value: "ケーブルなし", Status: "observed", Source: "description"},
			{Key: "damage", Value: "小さな傷", Status: "inferred", Source: "none"}, // 出どころなし → unknown
			{Key: "hacked", Value: "x", Status: "observed", Source: "photo"},   // 知らない項目は捨てる
		},
		MissingKeys: []string{"model", "hacked", "model"},
	}
	r := NormalizeAnalyze(raw, testCategories)

	if r.CategoryID != 1 || r.Name != "Anker 733" || r.Condition != ConditionGood {
		t.Errorf("basic = %+v", r)
	}
	if len(r.Attributes) != 5 { // brand, model, max_output_w, damage, accessories
		t.Fatalf("attributes = %d", len(r.Attributes))
	}
	if a := attr(r, "brand"); a.Status != StatusObserved || *a.Value != "Anker" || *a.Source != SourcePhoto {
		t.Errorf("brand = %+v", a)
	}
	if a := attr(r, "model"); a.Status != StatusUnknown || a.Value != nil || a.Source != nil {
		t.Errorf("model = %+v", a)
	}
	if a := attr(r, "max_output_w"); a.Status != StatusObserved {
		t.Errorf("max_output_w = %+v", a)
	}
	if a := attr(r, "accessories"); a.Status != StatusUserConfirmed || *a.Source != SourceDescription {
		t.Errorf("accessories = %+v", a)
	}
	if a := attr(r, "damage"); a.Status != StatusUnknown {
		t.Errorf("damage = %+v", a)
	}
	if len(r.MissingKeys) != 1 || r.MissingKeys[0] != "model" {
		t.Errorf("missing = %v", r.MissingKeys)
	}
}

func TestNormalizeAnalyze_UnknownCategoryAndCondition(t *testing.T) {
	r := NormalizeAnalyze(RawAnalyzeResult{CategoryName: "宇宙船", Condition: "excellent"}, testCategories)
	if r.CategoryID != 7 || r.Condition != ConditionGood {
		t.Errorf("got category %d condition %s", r.CategoryID, r.Condition)
	}
	for _, a := range r.Attributes {
		if a.Status != StatusUnknown {
			t.Errorf("%s should be unknown", a.Key)
		}
	}
}

func TestNormalizeAttributes(t *testing.T) {
	s := func(v string) *string { return &v }
	src := func(v AttributeSource) *AttributeSource { return &v }
	cat := testCategories[0]
	got := NormalizeAttributes(cat, []Attribute{
		{Key: "brand", Value: s("Anker"), Status: StatusObserved, Source: src(SourcePhoto)},
		{Key: "model", Value: s("A1651"), Status: StatusObserved, Source: src(SourceUser)},     // 出品者が直した → user_confirmed
		{Key: "max_output_w", Value: s(" "), Status: StatusObserved, Source: src(SourcePhoto)}, // 空 → unknown
		{Key: "damage", Value: s("なし"), Status: StatusUserConfirmed, Source: src(SourcePhoto)}, // 写真なのに user_confirmed → inferred
		{Key: "evil", Value: s("x"), Status: StatusObserved, Source: src(SourcePhoto)},
	})
	r := AnalyzeResult{Attributes: got}
	if len(got) != 5 {
		t.Fatalf("len = %d", len(got))
	}
	if a := attr(r, "model"); a.Status != StatusUserConfirmed {
		t.Errorf("model = %+v", a)
	}
	if a := attr(r, "max_output_w"); a.Status != StatusUnknown || a.Value != nil {
		t.Errorf("max_output_w = %+v", a)
	}
	if a := attr(r, "damage"); a.Status != StatusInferred {
		t.Errorf("damage = %+v", a)
	}
	if a := attr(r, "accessories"); a.Status != StatusUnknown {
		t.Errorf("accessories = %+v", a)
	}
}
