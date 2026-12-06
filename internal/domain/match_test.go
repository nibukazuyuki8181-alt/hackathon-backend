package domain

import (
	"testing"
	"time"
)

func TestMeetsConditionAndOverlap(t *testing.T) {
	if !MeetsCondition(ConditionGood, ConditionFair) || MeetsCondition(ConditionPoor, ConditionGood) || !MeetsCondition(ConditionFair, ConditionFair) {
		t.Error("MeetsCondition")
	}
	p := uint32(5000)
	if ok, w := PriceOverlap(p, 7000); !ok || w != 2000 {
		t.Errorf("overlap = %v %d", ok, w)
	}
	if ok, _ := PriceOverlap(p, 4000); ok {
		t.Error("should not overlap")
	}
}

func TestMaskMoney(t *testing.T) {
	got := MaskMoney("定価12,800円でした。¥9000なら即決。1年使用、65W")
	if got != "定価［金額］でした。［金額］なら即決。1年使用、65W" {
		t.Errorf("got %q", got)
	}
}

func TestRankCandidates(t *testing.T) {
	now := time.Now()
	cs := []Candidate{
		{MatchID: 1, Status: MatchPossible, OverlapWidth: 9000},
		{MatchID: 2, Status: MatchYes, OverlapWidth: 1000, RegisteredAt: now},
		{MatchID: 3, Status: MatchYes, OverlapWidth: 3000},
		{MatchID: 4, Status: MatchYes, OverlapWidth: 1000, PreferredHits: 2, RegisteredAt: now.Add(time.Hour)},
		{MatchID: 5, Status: MatchYes, OverlapWidth: 1000, RegisteredAt: now.Add(-time.Hour)},
	}
	got := RankCandidates(cs)
	want := []uint64{4, 3, 5, 2, 1} // あればうれしい条件の一致数が、金額の重なりより先
	for i, c := range got {
		if c.MatchID != want[i] {
			t.Fatalf("order = %v", got)
		}
	}
}

func TestNormalizeJudgement(t *testing.T) {
	in := JudgeMatchInput{Intent: IntentPublicView{Preferred: []Criterion{{}}}}
	// 点数が基準に届いていても、確かめられなかった「必ずほしい」条件があれば「一致の可能性あり」
	j := NormalizeJudgement(MatchJudgement{Score: 85, UnconfirmedKeys: []string{"model"}, PreferredHits: 5}, in, 70)
	if j.Status != MatchPossible || j.PreferredHits != 1 {
		t.Errorf("got %+v", j)
	}
	if j := NormalizeJudgement(MatchJudgement{Score: 70, UnconfirmedKeys: []string{}}, in, 70); j.Status != MatchYes {
		t.Errorf("score at the threshold should match: %+v", j)
	}
	// 基準に届かなければ、AI が何を書いても「不一致」（交渉しない）
	if j := NormalizeJudgement(MatchJudgement{Status: MatchYes, Score: 69, UnconfirmedKeys: []string{}}, in, 70); j.Status != MatchNo {
		t.Errorf("score below the threshold should be no_match: %+v", j)
	}
	if j := NormalizeJudgement(MatchJudgement{Score: 140}, in, 70); j.Score != 100 || j.Status != MatchYes || j.UnconfirmedKeys == nil {
		t.Errorf("score should be clamped: %+v", j)
	}
	if j := NormalizeJudgement(MatchJudgement{Score: -3}, in, 0); j.Score != 0 {
		t.Errorf("score should be clamped: %+v", j)
	}
}

// 点数がいちばん先。同じ点数なら、今までの順（一致の確かさ → あればうれしい条件の数 → 金額の重なり → 登録の早さ）。
func TestRankCandidates_ScoreFirst(t *testing.T) {
	cs := []Candidate{
		{MatchID: 1, Status: MatchYes, Score: 75, PreferredHits: 3, OverlapWidth: 9000},
		{MatchID: 2, Status: MatchPossible, Score: 90},
		{MatchID: 3, Status: MatchYes, Score: 90},
	}
	got := RankCandidates(cs)
	if got[0].MatchID != 3 || got[1].MatchID != 2 || got[2].MatchID != 1 {
		t.Fatalf("order = %+v", got)
	}
}
