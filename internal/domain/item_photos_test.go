package domain

import "testing"

func TestMergePhotoAttributes(t *testing.T) {
	s := func(v string) *string { return &v }
	photo, user, desc := SourcePhoto, SourceUser, SourceDescription
	current := []Attribute{
		{Key: "brand", Value: s("Anker"), Status: StatusUserConfirmed, Source: &user},      // 出品者が確かめた値
		{Key: "model", Status: StatusUnknown},                                              // 未確認
		{Key: "max_output_w", Value: s("45"), Status: StatusInferred, Source: &photo},      // 推定
		{Key: "ports", Value: s("2"), Status: StatusObserved, Source: &photo},              // すでに写真から読めている
		{Key: "damage", Status: StatusUnknown},                                             // 未確認のまま（写真から読めなかった）
		{Key: "accessories", Value: s("ケーブル"), Status: StatusUserConfirmed, Source: &desc}, // 説明文に書いてあった
		{Key: PSEMarkKey, Status: StatusUnknown},
	}
	read := []Attribute{
		{Key: "brand", Value: s("ANKER"), Status: StatusObserved, Source: &photo},        // 表記がちがうだけ → 食い違いにしない
		{Key: "model", Value: s(" A1651 "), Status: StatusObserved, Source: &photo},      // 未確認 → 埋める
		{Key: "max_output_w", Value: s("65"), Status: StatusObserved, Source: &photo},    // 推定 → はっきり読めた値で置きかえる
		{Key: "ports", Value: s("3"), Status: StatusObserved, Source: &photo},            // すでに読めている値と違う → 食い違い
		{Key: "damage", Value: s("小さな傷"), Status: StatusInferred, Source: &photo},        // 推定は使わない
		{Key: "accessories", Value: s("なし"), Status: StatusObserved, Source: &photo},     // 確かめた値と違う → 食い違い
		{Key: "capacity_mah", Value: s("10000"), Status: StatusObserved, Source: &photo}, // 出品にない項目 → 足さない
	}
	merged, filled, conflicts := MergePhotoAttributes(current, read, true)
	if len(merged) != len(current) {
		t.Fatalf("merged = %+v", merged)
	}
	by := map[string]Attribute{}
	for i, a := range merged {
		if a.Key != current[i].Key {
			t.Errorf("order changed at %d: %s", i, a.Key)
		}
		by[a.Key] = a
	}
	// 未確認・推定だけが、写真からの値（observed）で埋まる
	if a := by["model"]; a.Status != StatusObserved || *a.Value != "A1651" || *a.Source != SourcePhoto {
		t.Errorf("model = %+v", a)
	}
	if a := by["max_output_w"]; a.Status != StatusObserved || *a.Value != "65" {
		t.Errorf("max_output_w = %+v", a)
	}
	if a := by[PSEMarkKey]; a.Status != StatusObserved || *a.Value != PSEMarkPresent {
		t.Errorf("pse_mark = %+v", a)
	}
	// 確かめた値・すでに読めている値は書き換えない
	if a := by["brand"]; a.Status != StatusUserConfirmed || *a.Value != "Anker" {
		t.Errorf("brand must not change: %+v", a)
	}
	if a := by["ports"]; *a.Value != "2" {
		t.Errorf("ports must not change: %+v", a)
	}
	if a := by["accessories"]; a.Status != StatusUserConfirmed || *a.Value != "ケーブル" {
		t.Errorf("accessories must not change: %+v", a)
	}
	if a := by["damage"]; a.Status != StatusUnknown || a.Value != nil {
		t.Errorf("an inferred reading must not fill: %+v", a)
	}
	if len(filled) != 3 || filled[0] != "model" || filled[1] != "max_output_w" || filled[2] != PSEMarkKey {
		t.Errorf("filled = %v", filled)
	}
	if len(conflicts) != 2 || conflicts[0] != (AttributeConflict{Key: "ports", Current: "2", Photo: "3"}) ||
		conflicts[1] != (AttributeConflict{Key: "accessories", Current: "ケーブル", Photo: "なし"}) {
		t.Errorf("conflicts = %+v", conflicts)
	}

	// 何も読めなければ、何も変わらない（filled・conflicts は空の並び。null にしない）
	same, filled, conflicts := MergePhotoAttributes(current, nil, false)
	if len(same) != len(current) || filled == nil || len(filled) != 0 || conflicts == nil || len(conflicts) != 0 {
		t.Errorf("nothing read: %v %v", filled, conflicts)
	}
	// PSE マークの項目がない出品（電池を内蔵しない商品）には、PSE マークを足さない
	plain, filled, _ := MergePhotoAttributes(current[:2], nil, true)
	if len(plain) != 2 || len(filled) != 0 {
		t.Errorf("pse on a non-battery item: %+v %v", plain, filled)
	}
	// すでに確かめてある PSE マークは、もう一度「埋まった」とは数えない
	done := []Attribute{{Key: PSEMarkKey, Value: s(PSEMarkPresent), Status: StatusUserConfirmed, Source: &user}}
	if _, filled, conflicts := MergePhotoAttributes(done, nil, true); len(filled) != 0 || len(conflicts) != 0 {
		t.Errorf("confirmed pse: %v %v", filled, conflicts)
	}
}

// 足せるのは、募集中か、金額を相談中の出品。まとまって購入者を待っている出品・売れた出品・削除した出品には足せない。
func TestCanAddPhotos(t *testing.T) {
	cases := []struct {
		name        string
		status      ItemStatus
		negotiation NegotiationStatus
		want        error
	}{
		{"募集中", ItemActive, "", nil},
		{"金額を相談中", ItemNegotiating, NegRunning, nil},
		{"まとまって購入者を待っている", ItemNegotiating, NegAgreed, ErrItemNegotiating},
		{"相談中のはずだが交渉が見つからない（念のため足さない）", ItemNegotiating, "", ErrItemNegotiating},
		{"売れた", ItemSold, "", ErrItemUnavailable},
		{"削除した", ItemDeleted, "", ErrItemUnavailable},
	}
	for _, c := range cases {
		if got := CanAddPhotos(c.status, c.negotiation); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

// 「確かめられなかった項目」から、確認済みになった項目を外す。名前はキーでも表示名でもよい。自由項目は残す。
func TestRemoveConfirmed(t *testing.T) {
	got := RemoveConfirmed([]string{"model", "最大出力(W)", "大きさ", "ブランド"}, []string{"model", "max_output_w", "pse_mark"})
	if len(got) != 2 || got[0] != "大きさ" || got[1] != "ブランド" {
		t.Errorf("got %v", got)
	}
	if got := RemoveConfirmed([]string{"型番"}, []string{"model"}); len(got) != 0 {
		t.Errorf("a label names the same attribute: %v", got)
	}
	if got := RemoveConfirmed(nil, []string{"model"}); got == nil || len(got) != 0 {
		t.Errorf("empty stays an empty list: %v", got)
	}
	if got := RemoveConfirmed([]string{"model"}, nil); len(got) != 1 {
		t.Errorf("nothing confirmed: %v", got)
	}
}
