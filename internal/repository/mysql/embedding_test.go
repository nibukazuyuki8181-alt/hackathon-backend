package mysql

import (
	"testing"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// ベクトルの保存と読み出し・作り直し（同じ行を書きかえる）・まだないものの一覧。
func TestEmbeddingRepository(t *testing.T) {
	w := newWorld(t)
	seller, buyer := w.user("seller"), w.user("buyer")
	it1, it2 := w.item(seller, 5000), w.item(seller, 6000)
	in := w.intent(buyer, 9000)
	r := NewEmbeddingRepository(w.db)
	if ids, err := r.Missing(w.ctx, domain.EmbedItem, 10); err != nil || len(ids) != 2 || ids[0] != it1.ID {
		t.Fatalf("missing items = %v %v", ids, err)
	}
	if err := r.Save(w.ctx, domain.EmbedItem, domain.Embedding{RefID: it1.ID, Hash: "h1", Vector: []float32{0.5, -1, 2}}); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(w.ctx, domain.EmbedItem, domain.Embedding{RefID: it1.ID, Hash: "h2", Vector: []float32{1, 2}}); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(w.ctx, domain.EmbedIntent, domain.Embedding{RefID: in.ID, Hash: "q", Vector: []float32{3}}); err != nil {
		t.Fatal(err)
	}
	got, err := r.Find(w.ctx, domain.EmbedItem, []uint64{it1.ID, it2.ID, in.ID})
	if err != nil || len(got) != 1 || got[it1.ID].Hash != "h2" || len(got[it1.ID].Vector) != 2 || got[it1.ID].Vector[1] != 2 {
		t.Fatalf("find = %+v %v", got, err)
	}
	if ids, _ := r.Missing(w.ctx, domain.EmbedItem, 10); len(ids) != 1 || ids[0] != it2.ID {
		t.Errorf("missing items after saving = %v", ids)
	}
	if ids, _ := r.Missing(w.ctx, domain.EmbedIntent, 10); len(ids) != 0 {
		t.Errorf("missing intents = %v", ids)
	}
}

// 採点の点数と類似度は保存され、残っている判定として読み戻せる。前の方式の判定（点数なし）は、基準点ちょうどとして読む。
func TestSaveMatch_Score(t *testing.T) {
	w := newWorld(t)
	seller, buyer := w.user("seller"), w.user("buyer")
	it, it2 := w.item(seller, 5000), w.item(seller, 5000)
	in := w.intent(buyer, 9000)
	m := NewMatchRepository(w.db)
	if _, err := m.SaveMatch(w.ctx, it.ID, in.ID, domain.MatchJudgement{Status: domain.MatchYes, Score: 88, Scored: true, Similarity: 0.71, UnconfirmedKeys: []string{}, Reason: "合う"}); err != nil {
		t.Fatal(err)
	}
	j, ok, err := m.StoredJudgement(w.ctx, it.ID, in.ID)
	if err != nil || !ok || j.Score != 88 || !j.Scored || j.Similarity < 0.7 || j.Similarity > 0.72 || j.Reason != "合う" {
		t.Errorf("stored = %+v %v %v", j, ok, err)
	}
	if _, err := m.SaveMatch(w.ctx, it2.ID, in.ID, domain.MatchJudgement{Status: domain.MatchPossible, UnconfirmedKeys: []string{"model"}}); err != nil {
		t.Fatal(err)
	}
	var score any
	_ = w.db.QueryRow(`SELECT score FROM matches WHERE item_id = ? AND purchase_intent_id = ?`, it2.ID, in.ID).Scan(&score)
	if score != nil {
		t.Errorf("an unscored judgement should keep score NULL: %v", score)
	}
	if j, ok, _ := m.StoredJudgement(w.ctx, it2.ID, in.ID); !ok || j.Scored || j.Score != domain.DefaultMatchMinScore {
		t.Errorf("unscored stored = %+v", j)
	}
	// 基準点に届かなかった（不一致）組み合わせは、相手の候補に出てこない（採点し直さない）
	if _, err := m.SaveMatch(w.ctx, it.ID, w.intent(buyer, 9000).ID, domain.MatchJudgement{Status: domain.MatchNo, Score: 30, Scored: true, UnconfirmedKeys: []string{}}); err != nil {
		t.Fatal(err)
	}
	if c, _ := openIntents(m.EligibleIntents(w.ctx, it, 3)); len(c) != 1 || c[0].ID != in.ID {
		t.Errorf("eligible = %+v, want only the judged intent", c)
	}
}

// openIntents / openItems は、まだ候補になる相手だけにする（もう候補にならない組み合わせは RuledOut を立てて返ってくる）。
func openIntents(cs []domain.EligibleIntent, err error) ([]domain.EligibleIntent, error) {
	var out []domain.EligibleIntent
	for _, c := range cs {
		if !c.RuledOut {
			out = append(out, c)
		}
	}
	return out, err
}

func openItems(cs []domain.EligibleItem, err error) ([]domain.EligibleItem, error) {
	var out []domain.EligibleItem
	for _, c := range cs {
		if !c.RuledOut {
			out = append(out, c)
		}
	}
	return out, err
}

// もう候補にならない組み合わせ（不一致）も、類似度の順位に数えるために RuledOut を立てて返る。
func TestEligible_RuledOutIsFlagged(t *testing.T) {
	w := newWorld(t)
	seller, buyer := w.user("seller"), w.user("buyer")
	it := w.item(seller, 5000)
	in := w.intent(buyer, 9000)
	m := NewMatchRepository(w.db)
	if _, err := m.SaveMatch(w.ctx, it.ID, in.ID, domain.MatchJudgement{Status: domain.MatchNo, Score: 20, Scored: true, UnconfirmedKeys: []string{}}); err != nil {
		t.Fatal(err)
	}
	if c, err := m.EligibleIntents(w.ctx, it, 3); err != nil || len(c) != 1 || !c[0].RuledOut || c[0].Judged {
		t.Errorf("intents = %+v %v", c, err)
	}
	if c, err := m.EligibleItems(w.ctx, in, 5); err != nil || len(c) != 1 || !c[0].RuledOut {
		t.Errorf("items = %+v %v", c, err)
	}
}
