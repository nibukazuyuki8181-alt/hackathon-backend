package domain

import (
	"strings"
	"testing"
	"unicode/utf8"
)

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

// AI が作った説明文の下書きは、出してよい文だけを返す。
func TestNormalizeGeneratedDescription(t *testing.T) {
	ok := "Anker のモバイルバッテリーです。色は黒で、写真では目立つ傷は見当たりません。1年ほど使用しました。ケーブルは付きません。"
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"そのまま", ok, ok},
		{"前後の空白を除く", " \n" + ok + "\n ", ok},
		{"改行をそろえる", "一段目です。\r\n\r\n\r\n\r\n二段目です。", "一段目です。\n\n二段目です。"},
		{"空", "  ", ""},
		{"返品不可", ok + "返品不可でお願いします。", ""},
		{"ノークレーム（全角・半角の違いを吸収）", ok + "ﾉｰｸﾚｰﾑでお願いします。", ""},
		{"NCNR", ok + " NC/NR です。", ""},
		{"出品できない分類の言葉", "手作りクッキーの詰め合わせです。", ""},
		{"連絡先", ok + "詳しくは 090-1234-5678 まで。", ""},
		{"アプリの外での支払い", ok + "銀行振込でお願いします。", ""},
		{"金額（円）", ok + "定価は 3,000円 でした。", ""},
		{"金額（万円）", ok + "1万円で買いました。", ""},
		{"金額（¥）", ok + "¥3000 です。", ""},
		{"数字と単位は金額ではない", "容量は 10000mAh、最大出力は 65W です。", "容量は 10000mAh、最大出力は 65W です。"},
		{"確かめてから出品する分類の言葉は止めない", "モバイルバッテリーです。充電器は付きません。", "モバイルバッテリーです。充電器は付きません。"},
	}
	for _, c := range cases {
		if got := NormalizeGeneratedDescription(c.in); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	// 2000文字で切る
	if got := NormalizeGeneratedDescription(strings.Repeat("あ", 2100)); utf8.RuneCountInString(got) != MaxGeneratedDescriptionLength {
		t.Errorf("length = %d", utf8.RuneCountInString(got))
	}
}
