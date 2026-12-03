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
	if ok, w := PriceOverlap(&p, 7000); !ok || w != 2000 {
		t.Errorf("overlap = %v %d", ok, w)
	}
	if ok, _ := PriceOverlap(&p, 4000); ok {
		t.Error("should not overlap")
	}
	if ok, w := PriceOverlap(nil, 7000); !ok || w != 7000 {
		t.Errorf("no floor = %v %d", ok, w)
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
	j := NormalizeJudgement(MatchJudgement{Status: MatchYes, UnconfirmedKeys: []string{"model"}, PreferredHits: 5}, in)
	if j.Status != MatchPossible || j.PreferredHits != 1 {
		t.Errorf("got %+v", j)
	}
	if NormalizeJudgement(MatchJudgement{Status: "maybe"}, in).Status != MatchNo {
		t.Error("unknown status should be no_match")
	}
}
