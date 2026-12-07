package domain

import "testing"

func attrWith(key, value string, status VerificationStatus) Attribute {
	src := SourcePhoto
	return Attribute{Key: key, Value: &value, Status: status, Source: &src}
}

func TestMissingRequired(t *testing.T) {
	cases := []struct {
		name  string
		attrs []Attribute
		want  int
	}{
		{"項目がない", nil, 1},
		{"未確認", []Attribute{{Key: "damage", Status: StatusUnknown}}, 1},
		{"空白だけ", []Attribute{attrWith("damage", "  ", StatusUserConfirmed)}, 1},
		{"写真から推測", []Attribute{attrWith("damage", "目立った傷や汚れなし", StatusInferred)}, 0},
		{"出品者が答えた", []Attribute{attrWith("damage", "角に小さな傷", StatusUserConfirmed)}, 0},
	}
	for _, c := range cases {
		if got := MissingRequired(c.attrs); len(got) != c.want || (c.want == 1 && got[0] != "damage") {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// 傷や汚れの選択肢は、商品の状態の名前と同じ言葉で、選ぶと状態がそろう。
func TestAttributeChoices(t *testing.T) {
	d := AttributeChoices("damage")
	want := []Condition{ConditionGood, ConditionFair, ConditionPoor}
	if len(d) != len(want) {
		t.Fatalf("damage = %+v", d)
	}
	for i, c := range d {
		if c.Condition != want[i] || c.Value != conditionLabel(want[i]) || c.Value == "" {
			t.Errorf("damage[%d] = %+v", i, c)
		}
	}
	for _, k := range []string{"accessories", "connection", "noise_cancelling", "lens_included", PSEMarkKey} {
		cs := AttributeChoices(k)
		if len(cs) < 2 {
			t.Errorf("%s: %+v", k, cs)
		}
		for _, c := range cs {
			if c.Condition != "" || c.Value == "" {
				t.Errorf("%s: %+v", k, c)
			}
		}
	}
	// 答えの形が決まらない項目は、選択肢を出さない（自由に書いてもらう）
	for _, k := range []string{"model", "brand", "color", "size", "unknown"} {
		if cs := AttributeChoices(k); cs != nil {
			t.Errorf("%s: %+v", k, cs)
		}
	}
}

func TestSellQuestions(t *testing.T) {
	unknown := func(k string) Attribute { return Attribute{Key: k, Status: StatusUnknown} }
	keys := func(qs []SellQuestion) []string {
		var out []string
		for _, q := range qs {
			out = append(out, q.Key)
		}
		return out
	}

	// 傷や汚れが分からなければ、必ず最初に聞く。付属品、AI が足りないとした項目（値のないもの・その商品の項目だけ）の順
	attrs := []Attribute{unknown("brand"), unknown("model"), unknown("connection"), attrWith("color", "白", StatusObserved), unknown("damage"), unknown("accessories")}
	qs := SellQuestions(attrs, []string{"model", "color", "hacked", "connection", "brand", "model"})
	if got := keys(qs); len(got) != 4 || got[0] != "damage" || got[1] != "accessories" || got[2] != "model" || got[3] != "connection" {
		t.Fatalf("keys = %v", got)
	}
	if !qs[0].Required || len(qs[0].Choices) != 3 || qs[1].Required || len(qs[1].Choices) == 0 || qs[2].Choices != nil || len(qs[3].Choices) != 2 {
		t.Errorf("questions = %+v", qs)
	}

	// 写真から読めていれば聞かない。付属品も分かっていれば、AI の項目だけ
	attrs = []Attribute{attrWith("damage", "目立った傷や汚れなし", StatusInferred), attrWith("accessories", "箱あり", StatusObserved), unknown("model")}
	if got := keys(SellQuestions(attrs, []string{"model"})); len(got) != 1 || got[0] != "model" {
		t.Errorf("keys = %v", got)
	}

	// 必ず要る項目のほかは MaxSellQuestions 件まで
	attrs = []Attribute{unknown("damage"), unknown("accessories"), unknown("brand"), unknown("model"), unknown("size")}
	if got := keys(SellQuestions(attrs, []string{"brand", "model", "size"})); len(got) != 1+MaxSellQuestions || got[0] != "damage" {
		t.Errorf("keys = %v", got)
	}
}
