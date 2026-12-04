package usecase

import (
	"context"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

type memMatches struct {
	intents []domain.Intent
	saved   map[uint64]domain.MatchJudgement // intentID → 判定
	started []domain.Candidate
	busyIDs map[uint64]bool // 交渉を始められない探しもの
	running int
}

func (m *memMatches) CandidateIntents(context.Context, domain.Item, []uint32, int) ([]domain.Intent, error) {
	return m.intents, nil
}
func (m *memMatches) CandidateItems(context.Context, domain.Intent, []uint32, int) ([]domain.ItemDetail, error) {
	return nil, nil
}
func (m *memMatches) SaveMatch(_ context.Context, _, intentID uint64, j domain.MatchJudgement) (uint64, error) {
	m.saved[intentID] = j
	return intentID * 10, nil
}
func (m *memMatches) StartNegotiation(_ context.Context, c domain.Candidate, _ int) (uint64, bool, error) {
	if m.busyIDs[c.IntentID] {
		return 0, false, nil
	}
	m.started = append(m.started, c)
	return 1, true, nil
}
func (m *memMatches) CountRunningNegotiations(context.Context) (int, error) { return m.running, nil }

func TestMatchItem(t *testing.T) {
	min := uint32(5000)
	items := &memItems{rows: map[uint64]domain.ItemDetail{1: {Item: domain.Item{ID: 1, OwnerID: 9, CategoryID: 1, Condition: domain.ConditionGood,
		MinPrice: &min, Status: domain.ItemActive, AcceptOffers: true}}}}
	now := time.Now()
	intent := func(id uint64, max uint32, cond domain.Condition, at time.Time) domain.Intent {
		return domain.Intent{ID: id, UserID: 2, MaxPrice: max, Status: domain.IntentActive, CreatedAt: at,
			Conditions: domain.IntentConditions{CategoryID: 1, DesiredCondition: cond}}
	}
	m := &memMatches{saved: map[uint64]domain.MatchJudgement{}, busyIDs: map[uint64]bool{}, intents: []domain.Intent{
		intent(11, 4000, domain.ConditionFair, now),                   // 金額が重ならない → Gemini を呼ばない
		intent(12, 9000, domain.ConditionNew, now),                    // 状態が希望に届かない → 不一致
		intent(13, 6000, domain.ConditionFair, now),                   // 一致の可能性あり
		intent(14, 6000, domain.ConditionFair, now.Add(-time.Hour)),   // 一致（いちばん良い）だが、ほかで交渉中
		intent(15, 5500, domain.ConditionFair, now.Add(-2*time.Hour)), // 一致
	}}
	m.busyIDs[14] = true
	calls := 0
	ai := &fakeAI{judge: func(in domain.JudgeMatchInput) domain.MatchJudgement {
		calls++
		if in.Item.Name == "" && calls == 1 { // 13 番目は possible
			return domain.MatchJudgement{Status: domain.MatchPossible, UnconfirmedKeys: []string{"model"}}
		}
		return domain.MatchJudgement{Status: domain.MatchYes}
	}}
	uc := NewMatchUsecase(m, items, &memIntents{rows: map[uint64]domain.Intent{}}, memCategories{}, nil, ai, 10, 5, 4)
	if err := uc.MatchItem(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Errorf("gemini calls = %d, want 3", calls)
	}
	if m.saved[11].Status != domain.MatchNoOverlap || m.saved[12].Status != domain.MatchNo || m.saved[13].Status != domain.MatchPossible {
		t.Errorf("saved = %+v", m.saved)
	}
	// 一致の中で金額の重なり（14: 1000, 15: 500）が大きい 14 が先だが交渉中なので、次の 15 と交渉する
	if len(m.started) != 1 || m.started[0].IntentID != 15 {
		t.Errorf("started = %+v", m.started)
	}

	m.running = 5
	if err := uc.MatchItem(context.Background(), 1); err != ErrBusy {
		t.Errorf("capacity: %v", err)
	}
}

// 「これ以上なら売る」が空欄の出品（必須にする前のもの）は、相手を探さない。
func TestMatchItem_BlankPriceIsSkipped(t *testing.T) {
	items := &memItems{rows: map[uint64]domain.ItemDetail{1: {Item: domain.Item{ID: 1, OwnerID: 9, CategoryID: 1, Condition: domain.ConditionGood,
		Status: domain.ItemActive, AcceptOffers: true}}}}
	m := &memMatches{saved: map[uint64]domain.MatchJudgement{}, busyIDs: map[uint64]bool{}, intents: []domain.Intent{
		{ID: 11, UserID: 2, MaxPrice: 9000, Status: domain.IntentActive, Conditions: domain.IntentConditions{CategoryID: 1, DesiredCondition: domain.ConditionFair}}}}
	uc := NewMatchUsecase(m, items, &memIntents{rows: map[uint64]domain.Intent{}}, memCategories{}, nil, &fakeAI{}, 10, 5, 4)
	if err := uc.MatchItem(context.Background(), 1); err != nil || len(m.saved) != 0 || len(m.started) != 0 {
		t.Errorf("blank price item matched: %v %+v %+v", err, m.saved, m.started)
	}
}
