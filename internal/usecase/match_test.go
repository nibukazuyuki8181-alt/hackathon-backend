package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

type memMatches struct {
	intents []domain.Intent
	saved   map[uint64]domain.MatchJudgement // intentID → 判定
	started []domain.Candidate
	busyIDs map[uint64]bool // 枠が埋まっていて、交渉を始められない探しもの
	// itemSlots は、出品の空き枠（0 なら数えない）。始めるたびに1つ減り、なくなったら StartItemFull
	itemSlots int
	limits    domain.MatchLimits // 最後に渡された上限
	running   int
	stored    map[uint64]domain.MatchJudgement // intentID → 前の判定（一致・一致の可能性あり）
}

func (m *memMatches) StoredJudgement(_ context.Context, _, intentID uint64) (domain.MatchJudgement, bool, error) {
	j, ok := m.stored[intentID]
	return j, ok, nil
}

func (m *memMatches) CandidateIntents(context.Context, domain.Item, []uint32, int, int) ([]domain.Intent, error) {
	return m.intents, nil
}
func (m *memMatches) CandidateItems(context.Context, domain.Intent, []uint32, int, int) ([]domain.ItemDetail, error) {
	return nil, nil
}
func (m *memMatches) SaveMatch(_ context.Context, _, intentID uint64, j domain.MatchJudgement) (uint64, error) {
	m.saved[intentID] = j
	return intentID * 10, nil
}
func (m *memMatches) StartNegotiation(_ context.Context, c domain.Candidate, _ int, limits domain.MatchLimits) (uint64, domain.StartResult, error) {
	m.limits = limits
	if m.busyIDs[c.IntentID] {
		return 0, domain.StartIntentFull, nil
	}
	if m.itemSlots > 0 && len(m.started) >= m.itemSlots {
		return 0, domain.StartItemFull, nil
	}
	m.started = append(m.started, c)
	m.running++
	return uint64(len(m.started)), domain.StartOK, nil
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
		intent(14, 6000, domain.ConditionFair, now.Add(-time.Hour)),   // 一致（いちばん良い）だが、探しものの枠が埋まっている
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
	// 1人ずつではなく、良い相手から順に、複数の相手と同時に交渉を始める。
	// 一致の中で金額の重なり（14: 1000, 15: 500）が大きい 14 が先だが、探しものの枠が埋まっているので飛ばし、15（一致）→ 13（一致の可能性あり）の順に始める
	if len(m.started) != 2 || m.started[0].IntentID != 15 || m.started[1].IntentID != 13 {
		t.Errorf("started = %+v", m.started)
	}
	if m.limits.PerIntent != domain.DefaultIntentParallel || m.limits.PerItem != domain.DefaultItemParallel {
		t.Errorf("limits = %+v, want the defaults (3 / 5)", m.limits)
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

func matchFixture() (*memItems, *memMatches) {
	min := uint32(5000)
	items := &memItems{rows: map[uint64]domain.ItemDetail{1: {Item: domain.Item{ID: 1, OwnerID: 9, CategoryID: 1, Condition: domain.ConditionGood,
		MinPrice: &min, Status: domain.ItemActive, AcceptOffers: true}}}}
	intent := func(id uint64) domain.Intent {
		return domain.Intent{ID: id, UserID: 2, MaxPrice: 6000, Status: domain.IntentActive,
			Conditions: domain.IntentConditions{CategoryID: 1, DesiredCondition: domain.ConditionFair}}
	}
	return items, &memMatches{saved: map[uint64]domain.MatchJudgement{}, busyIDs: map[uint64]bool{}, stored: map[uint64]domain.MatchJudgement{},
		intents: []domain.Intent{intent(21), intent(22), intent(23)}}
}

// 一度「一致」と判定したが交渉に進めなかった組み合わせ（相手がほかで交渉中だった など）は、
// 次の機会に Gemini を呼び直さずに候補として使う。
func TestMatchItem_ReusesStoredJudgement(t *testing.T) {
	items, m := matchFixture()
	m.stored[21] = domain.MatchJudgement{Status: domain.MatchYes, UnconfirmedKeys: []string{}, PreferredHits: 3}
	m.stored[22] = domain.MatchJudgement{Status: domain.MatchPossible, UnconfirmedKeys: []string{"model"}}
	calls := 0
	ai := &fakeAI{judge: func(domain.JudgeMatchInput) domain.MatchJudgement {
		calls++
		return domain.MatchJudgement{Status: domain.MatchNo}
	}}
	uc := NewMatchUsecase(m, items, &memIntents{rows: map[uint64]domain.Intent{}}, memCategories{}, nil, ai, 10, 5, 4)
	if err := uc.MatchItem(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if calls != 1 { // 23 だけ判定する
		t.Errorf("gemini calls = %d, want 1", calls)
	}
	// 21（一致・あればうれしい条件3つ）→ 22（一致の可能性あり）の順に、どちらとも交渉を始める
	if len(m.started) != 2 || m.started[0].IntentID != 21 || m.started[0].PreferredHits != 3 || m.started[1].IntentID != 22 {
		t.Errorf("started = %+v", m.started)
	}
}

// 1つの出品は、枠（ITEM_MAX_PARALLEL）が埋まるまで、良い相手から順に交渉を始める。埋まったら、残りの候補は始めない。
// 枠がすでに埋まっている出品は、判定（Gemini）もしない。
func TestMatchItem_StartsUntilItemSlotsAreFull(t *testing.T) {
	items, m := matchFixture()
	m.itemSlots = 2
	ai := &fakeAI{judge: func(domain.JudgeMatchInput) domain.MatchJudgement {
		return domain.MatchJudgement{Status: domain.MatchYes}
	}}
	uc := NewMatchUsecase(m, items, &memIntents{rows: map[uint64]domain.Intent{}}, memCategories{}, nil, ai, 10, 0, 4).
		WithLimits(domain.MatchLimits{PerIntent: 3, PerItem: 2})
	if err := uc.MatchItem(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if len(m.started) != 2 || m.limits.PerItem != 2 {
		t.Fatalf("started = %+v limits = %+v, want 2 negotiations", m.started, m.limits)
	}

	d := items.rows[1]
	d.NegotiatingCount, d.MatchedCount = 1, 1
	items.rows[1] = d
	m.saved, m.started = map[uint64]domain.MatchJudgement{}, nil
	if err := uc.MatchItem(context.Background(), 1); err != nil || len(m.saved) != 0 || len(m.started) != 0 {
		t.Errorf("full item was matched again: %v saved=%+v started=%+v", err, m.saved, m.started)
	}
}

// 全体の上限（同時に進める交渉の数）に途中で達したら、そこまでに始めた交渉はそのままにして、job をあとでやり直す。
func TestMatchItem_StopsAtGlobalCapacity(t *testing.T) {
	items, m := matchFixture()
	m.running = 3
	ai := &fakeAI{judge: func(domain.JudgeMatchInput) domain.MatchJudgement {
		return domain.MatchJudgement{Status: domain.MatchYes}
	}}
	uc := NewMatchUsecase(m, items, &memIntents{rows: map[uint64]domain.Intent{}}, memCategories{}, nil, ai, 10, 5, 4)
	if err := uc.MatchItem(context.Background(), 1); !errors.Is(err, ErrBusy) {
		t.Fatalf("err = %v, want ErrBusy", err)
	}
	if len(m.started) != 2 {
		t.Errorf("started = %+v, want 2 (3 running + 2 = the limit 5)", m.started)
	}
}

// 1つの探しものには、枠（INTENT_MAX_PARALLEL＝3件）が埋まるまで商品を並べる。4件目からは始めない。
// 枠が埋まっている出品は飛ばして、次の商品へ進む。
func TestMatchIntent_LinesUpThreeItems(t *testing.T) {
	min := uint32(5000)
	item := func(id uint64, at time.Time) domain.ItemDetail {
		return domain.ItemDetail{Item: domain.Item{ID: id, OwnerID: 9, CategoryID: 1, Condition: domain.ConditionGood, MinPrice: &min,
			Status: domain.ItemActive, AcceptOffers: true, CreatedAt: at}}
	}
	now := time.Now()
	m := &itemMatches{memMatches: memMatches{saved: map[uint64]domain.MatchJudgement{}}, fullItems: map[uint64]bool{32: true}}
	for i := uint64(31); i <= 36; i++ {
		m.items = append(m.items, item(i, now.Add(time.Duration(i)*time.Minute)))
	}
	intents := &memIntents{rows: map[uint64]domain.Intent{7: {ID: 7, UserID: 2, MaxPrice: 6000, Status: domain.IntentActive,
		Conditions: domain.IntentConditions{CategoryID: 1, DesiredCondition: domain.ConditionFair}}}}
	ai := &fakeAI{judge: func(domain.JudgeMatchInput) domain.MatchJudgement {
		return domain.MatchJudgement{Status: domain.MatchYes}
	}}
	uc := NewMatchUsecase(m, &memItems{rows: map[uint64]domain.ItemDetail{}}, intents, memCategories{}, nil, ai, 10, 0, 4)
	if err := uc.MatchIntent(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	// 登録の早い順に 31・(32 は枠が埋まっている)・33・34 の3件。35・36 は始めない
	if len(m.started) != 3 || m.started[0].ItemID != 31 || m.started[1].ItemID != 33 || m.started[2].ItemID != 34 {
		t.Fatalf("started = %+v", m.started)
	}

	// もう3件並んでいる探しものは、判定（Gemini）もしない
	in := intents.rows[7]
	in.Candidates = []domain.IntentCandidate{{NegotiationID: 1, Status: domain.NegAgreed}, {NegotiationID: 2, Status: domain.NegRunning}, {NegotiationID: 3, Status: domain.NegRunning}}
	intents.rows[7] = in
	m.saved, m.started = map[uint64]domain.MatchJudgement{}, nil
	if err := uc.MatchIntent(context.Background(), 7); err != nil || len(m.saved) != 0 || len(m.started) != 0 {
		t.Errorf("full intent was matched again: %v saved=%+v started=%+v", err, m.saved, m.started)
	}
}

// itemMatches は、探しものの側から探すとき用（候補は出品。探しものの枠は3件）。
type itemMatches struct {
	memMatches
	items     []domain.ItemDetail
	fullItems map[uint64]bool // 枠が埋まっている出品
}

func (m *itemMatches) CandidateItems(context.Context, domain.Intent, []uint32, int, int) ([]domain.ItemDetail, error) {
	return m.items, nil
}
func (m *itemMatches) SaveMatch(_ context.Context, itemID, _ uint64, j domain.MatchJudgement) (uint64, error) {
	m.saved[itemID] = j
	return itemID * 10, nil
}
func (m *itemMatches) StartNegotiation(_ context.Context, c domain.Candidate, _ int, limits domain.MatchLimits) (uint64, domain.StartResult, error) {
	if m.fullItems[c.ItemID] {
		return 0, domain.StartItemFull, nil
	}
	if len(m.started) >= limits.PerIntent {
		return 0, domain.StartIntentFull, nil
	}
	m.started = append(m.started, c)
	return uint64(len(m.started)), domain.StartOK, nil
}

// AI が混んでいたら、その回は最初の1件で打ち切って、あとでやり直す（残りも同じように待たされるだけなので）。
func TestMatchItem_StopsAtFirstBusy(t *testing.T) {
	items, m := matchFixture()
	calls := 0
	ai := &fakeAI{err: domain.ErrAIBusy, judge: func(domain.JudgeMatchInput) domain.MatchJudgement {
		calls++
		return domain.MatchJudgement{}
	}}
	uc := NewMatchUsecase(m, items, &memIntents{rows: map[uint64]domain.Intent{}}, memCategories{}, nil, ai, 10, 5, 4)
	if err := uc.MatchItem(context.Background(), 1); !errors.Is(err, domain.ErrAIBusy) {
		t.Fatalf("err = %v", err)
	}
	if calls != 1 || len(m.saved) != 0 || len(m.started) != 0 {
		t.Errorf("calls=%d saved=%+v started=%+v", calls, m.saved, m.started)
	}
}
