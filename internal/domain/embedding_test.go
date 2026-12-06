package domain

import (
	"math"
	"strings"
	"testing"
)

// ベクトルにする文章に、非公開の金額（出品の「これ以上なら売る」・探しものの「これ以下なら買う」）と、文中の金額を入れない。
func TestEmbedText_NoPrivatePrice(t *testing.T) {
	min := uint32(12345)
	color := "青（定価 15800）"
	item := ItemDetail{Item: Item{Name: "SEIKO 5 自動巻き", MinPrice: &min, Condition: ConditionGood,
		Description: "12,800円で買いました。文字盤は青", Knowledge: "定価は3万円の機械式腕時計"},
		Attributes: []Attribute{{Key: "color", Value: &color}}}
	text := ItemEmbedText(item, "腕時計")
	for _, bad := range []string{"12345", "12,800", "3万円", "15800"} {
		if strings.Contains(text, bad) {
			t.Errorf("item text contains %q: %s", bad, text)
		}
	}
	if !strings.Contains(text, "SEIKO 5") || !strings.Contains(text, "腕時計") || !strings.Contains(text, "文字盤は青") {
		t.Errorf("item text lost the content: %s", text)
	}
	in := Intent{OriginalText: "父の誕生日プレゼント。5,000円以下なら買う", MaxPrice: 4321,
		Conditions: IntentConditions{Summary: "予算 5000 の贈り物", Preferred: []Criterion{{Key: CustomKey, Label: "用途", Value: "仕事で使える"}}}}
	text = IntentEmbedText(in, "")
	for _, bad := range []string{"4321", "5,000", "5000"} {
		if strings.Contains(text, bad) {
			t.Errorf("intent text contains %q: %s", bad, text)
		}
	}
	if !strings.Contains(text, "父の誕生日プレゼント") || !strings.Contains(text, "仕事で使える") {
		t.Errorf("intent text lost the content: %s", text)
	}
}

func TestCosineAndVectorCodec(t *testing.T) {
	a := []float32{1, 0, 0.5}
	if got := DecodeVector(EncodeVector(a)); len(got) != 3 || got[2] != 0.5 {
		t.Fatalf("codec = %v", got)
	}
	// 長さが1でないベクトル（次元を減らしたもの）でも、向きだけで比べる
	if c := Cosine([]float32{2, 0}, []float32{0.5, 0}); math.Abs(c-1) > 1e-9 {
		t.Errorf("cosine = %v", c)
	}
	if Cosine([]float32{1}, []float32{1, 0}) != 0 || Cosine([]float32{0, 0}, []float32{1, 0}) != 0 {
		t.Error("mismatched or zero vectors should be 0")
	}
	if EmbedHash("m", "a") == EmbedHash("m2", "a") {
		t.Error("hash should depend on the model")
	}
}

// 採点する相手の選び方: 判定が残っている相手はいつも入れ、ベクトルのある相手は類似度の上位 k 件（分類をまたいでよい）、
// ベクトルのない相手は分類の木の中から登録の早い順に補う。
func TestPickCandidates(t *testing.T) {
	q := []float32{1, 0}
	vecs := map[uint64]Embedding{
		1: {Vector: []float32{0, 1}},    // 似ていない
		2: {Vector: []float32{1, 0.1}},  // よく似ている（分類の外）
		3: {Vector: []float32{1, 0.5}},  // 似ている
		4: {Vector: []float32{0.1, 1}},  // 判定が残っている
		7: {Vector: []float32{1, 0, 0}}, // 次元が違う（モデルを変えた）→ ベクトルなしとして扱う
	}
	pool := []PoolEntry{{ID: 1, InCategory: true}, {ID: 2}, {ID: 3, InCategory: true}, {ID: 4, Judged: true},
		{ID: 5, InCategory: true}, {ID: 6}, {ID: 7, InCategory: true}, {ID: 8, InCategory: true}}
	got := PickCandidates(q, pool, vecs, 2, 2)
	ids := []uint64{}
	for _, p := range got {
		ids = append(ids, p.ID)
	}
	want := []uint64{4, 2, 3, 5, 7} // 判定あり → 類似度の上位2件 → ベクトルのない分類の中から2件（6 は分類の外、8 は3件目）
	if len(ids) != len(want) {
		t.Fatalf("picked = %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("picked = %v, want %v", ids, want)
		}
	}
	if got[1].Similarity <= got[2].Similarity || got[3].Similarity != 0 {
		t.Errorf("similarity = %+v", got)
	}
	// 自分のベクトルがない（Embedding を使わない）ときは、今までどおり分類の木の中から登録の早い順
	got = PickCandidates(nil, pool, vecs, 2, 3)
	if len(got) != 4 || got[0].ID != 4 || got[1].ID != 1 || got[2].ID != 3 || got[3].ID != 5 {
		t.Errorf("without a query = %+v", got)
	}
}

// もう候補にならない相手（不一致だった など）も順位に数える。探し直しても、上位 k 件の外までは進まない。
func TestPickCandidates_DoneKeepsTheWindow(t *testing.T) {
	q := []float32{1, 0}
	vecs := map[uint64]Embedding{1: {Vector: []float32{1, 0}}, 2: {Vector: []float32{1, 0.2}}, 3: {Vector: []float32{1, 1}}}
	pool := []PoolEntry{{ID: 1, Done: true}, {ID: 2}, {ID: 3}}
	got := PickCandidates(q, pool, vecs, 2, 10)
	if len(got) != 1 || got[0].ID != 2 {
		t.Errorf("picked = %+v, want only 2 (1 is done but still counts in the top 2, 3 is outside)", got)
	}
}
