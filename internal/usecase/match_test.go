package usecase

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// memMatches は、出品の側から探すとき用（候補は探しもの）。
type memMatches struct {
	mu      sync.Mutex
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

func (m *memMatches) EligibleIntents(context.Context, domain.Item, int) ([]domain.EligibleIntent, error) {
	var out []domain.EligibleIntent
	for _, in := range m.intents {
		_, judged := m.stored[in.ID]
		out = append(out, domain.EligibleIntent{ID: in.ID, CategoryID: in.Conditions.CategoryID, MaxPrice: in.MaxPrice,
			DesiredCondition: in.Conditions.DesiredCondition, RegisteredAt: in.CreatedAt, Judged: judged})
	}
	return out, nil
}
func (m *memMatches) EligibleItems(context.Context, domain.Intent, int) ([]domain.EligibleItem, error) {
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

// intentRows は、探しものを Find で引けるようにする。
func intentRows(list []domain.Intent) *memIntents {
	rows := map[uint64]domain.Intent{}
	for _, in := range list {
		rows[in.ID] = in
	}
	return &memIntents{rows: rows}
}

// counter は、並べて呼ばれる採点の回数を数える。
type counter struct{ n atomic.Int32 }

func (c *counter) add() int { return int(c.n.Add(1)) }
func (c *counter) get() int { return int(c.n.Load()) }

func TestMatchItem(t *testing.T) {
	min := uint32(5000)
	items := &memItems{rows: map[uint64]domain.ItemDetail{1: {Item: domain.Item{ID: 1, OwnerID: 9, CategoryID: 1, Condition: domain.ConditionGood,
		MinPrice: &min, Status: domain.ItemActive, AcceptOffers: true}}}}
	now := time.Now()
	intent := func(id uint64, max uint32, cond domain.Condition, at time.Time) domain.Intent {
		return domain.Intent{ID: id, UserID: 2, MaxPrice: max, Status: domain.IntentActive, CreatedAt: at, OriginalText: "充電器",
			Conditions: domain.IntentConditions{CategoryID: 1, DesiredCondition: cond, Summary: "探しもの" + strconv.FormatUint(id, 10)}}
	}
	m := &memMatches{saved: map[uint64]domain.MatchJudgement{}, busyIDs: map[uint64]bool{}, intents: []domain.Intent{
		intent(11, 4000, domain.ConditionFair, now),                   // 金額が重ならない → 採点しない
		intent(12, 9000, domain.ConditionNew, now),                    // 状態が希望に届かない → 採点しない
		intent(13, 6000, domain.ConditionFair, now),                   // 75点・確かめられない条件あり → 一致の可能性あり
		intent(14, 6000, domain.ConditionFair, now.Add(-time.Hour)),   // 95点（いちばん良い）だが、探しものの枠が埋まっている
		intent(15, 5500, domain.ConditionFair, now.Add(-2*time.Hour)), // 90点 → 一致
		intent(16, 9000, domain.ConditionFair, now),                   // 50点 → 基準点に届かない（不一致として保存。交渉しない）
	}}
	m.busyIDs[14] = true
	scores := map[uint64]int{13: 75, 14: 95, 15: 90, 16: 50}
	var calls counter
	uc := NewMatchUsecase(m, items, intentRows(m.intents), memCategories{}, nil, &scoreAI{scores: scores, calls: &calls, keys: map[uint64][]string{13: {"model"}}}, 10, 5, 4)
	if err := uc.MatchItem(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if calls.get() != 4 {
		t.Errorf("gemini calls = %d, want 4", calls.get())
	}
	if _, ok := m.saved[11]; ok {
		t.Error("a pair whose prices do not overlap should not be judged nor saved")
	}
	if m.saved[13].Status != domain.MatchPossible || m.saved[15].Status != domain.MatchYes || m.saved[16].Status != domain.MatchNo || m.saved[16].Score != 50 {
		t.Errorf("saved = %+v", m.saved)
	}
	// 点数の高い順（14: 95 は枠が埋まっているので飛ばす）→ 15（90）→ 13（75）。16（50）は始めない
	if len(m.started) != 2 || m.started[0].IntentID != 15 || m.started[1].IntentID != 13 || m.started[0].Score != 90 {
		t.Errorf("started = %+v", m.started)
	}
	if m.limits.PerIntent != domain.DefaultIntentParallel || m.limits.PerItem != domain.DefaultItemParallel {
		t.Errorf("limits = %+v, want the defaults (9 / 9)", m.limits)
	}

	m.running = 5
	if err := uc.MatchItem(context.Background(), 1); err != ErrBusy {
		t.Errorf("capacity: %v", err)
	}
}

// scoreAI は、探しもの（出品の側から探すとき）または出品（探しものの側から探すとき）ごとに決めた点数を返す採点係。
type scoreAI struct {
	fakeAI
	scores map[uint64]int      // 相手の ID → 点数
	keys   map[uint64][]string // 相手の ID → 確かめられなかった条件
	calls  *counter
	busy   map[uint64]bool // 混雑で失敗する相手
	byItem bool            // 相手が出品（探しものの側から探す）
}

func (a *scoreAI) JudgeMatch(_ context.Context, in domain.JudgeMatchInput) (domain.MatchJudgement, error) {
	a.calls.add()
	if !a.byItem && in.IntentText == "" && in.Intent.Summary == "" {
		return domain.MatchJudgement{}, errors.New("empty input")
	}
	id := idOf(in, a.byItem)
	if a.busy[id] {
		return domain.MatchJudgement{}, domain.ErrAIBusy
	}
	return domain.MatchJudgement{Score: a.scores[id], Scored: true, UnconfirmedKeys: a.keys[id]}, nil
}

// idOf は、採点の入力から相手の ID を読む（テストでは、相手の要約・商品名に ID を入れておく）。
func idOf(in domain.JudgeMatchInput, byItem bool) uint64 {
	var s string
	if byItem {
		s = in.Item.Name
	} else {
		s = in.Intent.Summary
	}
	var n uint64
	for _, r := range s {
		if r >= '0' && r <= '9' {
			n = n*10 + uint64(r-'0')
		}
	}
	return n
}

// 「これ以上なら売る」が空欄の出品（必須にする前のもの）は、相手を探さない。
func TestMatchItem_BlankPriceIsSkipped(t *testing.T) {
	items := &memItems{rows: map[uint64]domain.ItemDetail{1: {Item: domain.Item{ID: 1, OwnerID: 9, CategoryID: 1, Condition: domain.ConditionGood,
		Status: domain.ItemActive, AcceptOffers: true}}}}
	m := &memMatches{saved: map[uint64]domain.MatchJudgement{}, busyIDs: map[uint64]bool{}, intents: []domain.Intent{
		{ID: 11, UserID: 2, MaxPrice: 9000, Status: domain.IntentActive, Conditions: domain.IntentConditions{CategoryID: 1, DesiredCondition: domain.ConditionFair}}}}
	uc := NewMatchUsecase(m, items, intentRows(m.intents), memCategories{}, nil, &fakeAI{}, 10, 5, 4)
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
			Conditions: domain.IntentConditions{CategoryID: 1, DesiredCondition: domain.ConditionFair, Summary: "探しもの" + strconv.FormatUint(id, 10)}}
	}
	return items, &memMatches{saved: map[uint64]domain.MatchJudgement{}, busyIDs: map[uint64]bool{}, stored: map[uint64]domain.MatchJudgement{},
		intents: []domain.Intent{intent(21), intent(22), intent(23)}}
}

// 一度「一致」と判定したが交渉に進めなかった組み合わせ（相手がほかで交渉中だった など）は、
// 次の機会に Gemini を呼び直さずに候補として使う。
func TestMatchItem_ReusesStoredJudgement(t *testing.T) {
	items, m := matchFixture()
	m.stored[21] = domain.MatchJudgement{Status: domain.MatchYes, Score: 80, UnconfirmedKeys: []string{}, PreferredHits: 3}
	m.stored[22] = domain.MatchJudgement{Status: domain.MatchPossible, Score: 80, UnconfirmedKeys: []string{"model"}}
	var calls counter
	ai := &scoreAI{scores: map[uint64]int{23: 10}, calls: &calls}
	uc := NewMatchUsecase(m, items, intentRows(m.intents), memCategories{}, nil, ai, 10, 5, 4)
	if err := uc.MatchItem(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if calls.get() != 1 { // 23 だけ採点する
		t.Errorf("gemini calls = %d, want 1", calls.get())
	}
	// 21（一致・あればうれしい条件3つ）→ 22（一致の可能性あり）の順に、どちらとも交渉を始める
	if len(m.started) != 2 || m.started[0].IntentID != 21 || m.started[0].PreferredHits != 3 || m.started[1].IntentID != 22 {
		t.Errorf("started = %+v", m.started)
	}
}

// 1つの出品は、枠（ITEM_MAX_PARALLEL）が埋まるまで、良い相手から順に交渉を始める。埋まったら、残りの候補は始めない。
// 枠がすでに埋まっている出品は、採点（Gemini）もしない。
func TestMatchItem_StartsUntilItemSlotsAreFull(t *testing.T) {
	items, m := matchFixture()
	m.itemSlots = 2
	uc := NewMatchUsecase(m, items, intentRows(m.intents), memCategories{}, nil, &fakeAI{}, 10, 0, 4).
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
	uc := NewMatchUsecase(m, items, intentRows(m.intents), memCategories{}, nil, &fakeAI{}, 10, 5, 4)
	if err := uc.MatchItem(context.Background(), 1); !errors.Is(err, ErrBusy) {
		t.Fatalf("err = %v, want ErrBusy", err)
	}
	if len(m.started) != 2 {
		t.Errorf("started = %+v, want 2 (3 running + 2 = the limit 5)", m.started)
	}
}

// 1つの探しものには、枠（INTENT_MAX_PARALLEL。ここでは3件）が埋まるまで商品を並べる。4件目からは始めない。
// 枠が埋まっている出品は飛ばして、次の商品へ進む。
func TestMatchIntent_LinesUpThreeItems(t *testing.T) {
	min := uint32(5000)
	now := time.Now()
	m := &itemMatches{memMatches: memMatches{saved: map[uint64]domain.MatchJudgement{}}, fullItems: map[uint64]bool{32: true}}
	items := &memItems{rows: map[uint64]domain.ItemDetail{}}
	for i := uint64(31); i <= 36; i++ {
		d := domain.ItemDetail{Item: domain.Item{ID: i, OwnerID: 9, CategoryID: 1, Condition: domain.ConditionGood, MinPrice: &min,
			Status: domain.ItemActive, AcceptOffers: true, CreatedAt: now.Add(time.Duration(i) * time.Minute)}}
		m.items = append(m.items, d)
		items.rows[i] = d
	}
	intents := &memIntents{rows: map[uint64]domain.Intent{7: {ID: 7, UserID: 2, MaxPrice: 6000, Status: domain.IntentActive,
		Conditions: domain.IntentConditions{CategoryID: 1, DesiredCondition: domain.ConditionFair}}}}
	uc := NewMatchUsecase(m, items, intents, memCategories{}, nil, &fakeAI{}, 10, 0, 4).WithLimits(domain.MatchLimits{PerIntent: 3, PerItem: 5})
	if err := uc.MatchIntent(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	// 同じ点数なら登録の早い順に 31・(32 は枠が埋まっている)・33・34 の3件。35・36 は始めない
	if len(m.started) != 3 || m.started[0].ItemID != 31 || m.started[1].ItemID != 33 || m.started[2].ItemID != 34 {
		t.Fatalf("started = %+v", m.started)
	}

	// もう3件並んでいる探しものは、採点（Gemini）もしない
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

func (m *itemMatches) EligibleItems(context.Context, domain.Intent, int) ([]domain.EligibleItem, error) {
	var out []domain.EligibleItem
	for _, d := range m.items {
		out = append(out, domain.EligibleItem{ID: d.ID, CategoryID: d.CategoryID, MinPrice: *d.MinPrice, Condition: d.Condition, RegisteredAt: d.CreatedAt})
	}
	return out, nil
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

// AI が混んでいた組み合わせがあれば、ほかの採点は保存して、交渉は始めずに、あとでやり直す（保存した分は採点し直さない）。
func TestMatchItem_BusyKeepsOtherJudgements(t *testing.T) {
	items, m := matchFixture()
	var calls counter
	ai := &scoreAI{scores: map[uint64]int{21: 90, 22: 90, 23: 20}, busy: map[uint64]bool{22: true}, calls: &calls}
	uc := NewMatchUsecase(m, items, intentRows(m.intents), memCategories{}, nil, ai, 10, 5, 4)
	if err := uc.MatchItem(context.Background(), 1); !errors.Is(err, domain.ErrAIBusy) {
		t.Fatalf("err = %v", err)
	}
	if calls.get() != 3 || len(m.saved) != 2 || m.saved[21].Status != domain.MatchYes || m.saved[23].Status != domain.MatchNo || len(m.started) != 0 {
		t.Errorf("calls=%d saved=%+v started=%+v", calls.get(), m.saved, m.started)
	}
}

// fakeEmbedder は、文章の中の目印の言葉で決まるベクトルを返す。
type fakeEmbedder struct {
	calls atomic.Int32
	vecs  map[string][]float32 // 目印 → ベクトル
}

func (f *fakeEmbedder) EmbedModel() string { return "fake@2" }
func (f *fakeEmbedder) Embed(_ context.Context, in []domain.EmbedInput) ([][]float32, error) {
	f.calls.Add(1)
	out := make([][]float32, len(in))
	for i, x := range in {
		out[i] = []float32{0, 0}
		for mark, v := range f.vecs {
			if containsText(x.Text, mark) {
				out[i] = v
			}
		}
	}
	return out, nil
}

func containsText(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

type memEmbeddings struct {
	mu   sync.Mutex
	rows map[domain.EmbedKind]map[uint64]domain.Embedding
}

func (m *memEmbeddings) Find(_ context.Context, kind domain.EmbedKind, ids []uint64) (map[uint64]domain.Embedding, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[uint64]domain.Embedding{}
	for _, id := range ids {
		if e, ok := m.rows[kind][id]; ok {
			out[id] = e
		}
	}
	return out, nil
}
func (m *memEmbeddings) Save(_ context.Context, kind domain.EmbedKind, e domain.Embedding) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rows[kind] == nil {
		m.rows[kind] = map[uint64]domain.Embedding{}
	}
	m.rows[kind][e.RefID] = e
	return nil
}
func (m *memEmbeddings) Missing(_ context.Context, kind domain.EmbedKind, limit int) ([]uint64, error) {
	return nil, nil
}

// 探しものの側から: ベクトルの類似度の上位 k 件を、分類をまたいで採点する。ベクトルのない出品は、分類の木の中だけから補う。
// 基準点に届かない商品とは交渉しない。探しもののベクトルは、文章が変わらなければ作り直さない。
func TestMatchIntent_PicksByEmbedding(t *testing.T) {
	min := uint32(1000)
	now := time.Now()
	m := &itemMatches{memMatches: memMatches{saved: map[uint64]domain.MatchJudgement{}}, fullItems: map[uint64]bool{}}
	items := &memItems{rows: map[uint64]domain.ItemDetail{}}
	add := func(id uint64, cat uint32, name string) {
		d := domain.ItemDetail{Item: domain.Item{ID: id, OwnerID: 9, CategoryID: cat, Name: name, Condition: domain.ConditionGood, MinPrice: &min,
			Status: domain.ItemActive, AcceptOffers: true, CreatedAt: now.Add(time.Duration(id) * time.Minute)}}
		m.items = append(m.items, d)
		items.rows[id] = d
	}
	add(41, 1, "充電器41")    // 分類は同じだが、要望から遠い
	add(42, 7, "財布42")     // 分類は違うが、要望に近い（父へのプレゼント）
	add(43, 7, "ネクタイ43")   // 分類は違うが、要望に近い
	add(44, 1, "ベクトルなし44") // ベクトルがない・分類の木の中 → 補う
	add(45, 7, "ベクトルなし45") // ベクトルがない・分類の外 → 補わない
	emb := &memEmbeddings{rows: map[domain.EmbedKind]map[uint64]domain.Embedding{}}
	for id, v := range map[uint64][]float32{41: {0, 1}, 42: {1, 0.1}, 43: {1, 0.3}} {
		_ = emb.Save(context.Background(), domain.EmbedItem, domain.Embedding{RefID: id, Vector: v})
	}
	fe := &fakeEmbedder{vecs: map[string][]float32{"父": {1, 0}}}
	intents := &memIntents{rows: map[uint64]domain.Intent{8: {ID: 8, UserID: 2, MaxPrice: 6000, Status: domain.IntentActive, OriginalText: "父の誕生日プレゼント",
		Conditions: domain.IntentConditions{CategoryID: 1, DesiredCondition: domain.ConditionFair}}}}
	var calls counter
	ai := &scoreAI{byItem: true, calls: &calls, scores: map[uint64]int{41: 90, 42: 85, 43: 60, 44: 75}}
	uc := NewMatchUsecase(m, items, intents, memCategories{}, nil, ai, 10, 0, 4).WithRecommend(fe, emb, 2, 70, 3)
	if err := uc.MatchIntent(context.Background(), 8); err != nil {
		t.Fatal(err)
	}
	// 採点するのは 42・43（類似度の上位2件）と 44（補い）。41 は類似度が低く、45 は分類の外なので採点しない
	if calls.get() != 3 || len(m.saved) != 3 {
		t.Fatalf("calls=%d saved=%+v", calls.get(), m.saved)
	}
	if _, ok := m.saved[41]; ok {
		t.Error("41 should not be judged (low similarity)")
	}
	if m.saved[42].Similarity < 0.9 || !m.saved[42].Scored || m.saved[43].Status != domain.MatchNo || m.saved[44].Similarity != 0 {
		t.Errorf("saved = %+v", m.saved)
	}
	// 交渉は基準点以上の 42（85）→ 44（75）。43（60）とは始めない
	if len(m.started) != 2 || m.started[0].ItemID != 42 || m.started[1].ItemID != 44 {
		t.Errorf("started = %+v", m.started)
	}
	if _, ok := emb.rows[domain.EmbedIntent][8]; !ok {
		t.Error("the intent's vector should be saved")
	}
	// もう一度探しても、文章が同じなら、探しもののベクトルは作り直さない
	before := fe.calls.Load()
	m.saved, m.started = map[uint64]domain.MatchJudgement{}, nil
	if err := uc.MatchIntent(context.Background(), 8); err != nil {
		t.Fatal(err)
	}
	if fe.calls.Load() != before {
		t.Errorf("the vector was made again for the same text")
	}
}

// 出品の側から: 出品のベクトルは、相手を探さない出品（金額が空欄）でも作る（ほかの探しものから見つけてもらえるように）。
func TestMatchItem_MakesItemVectorFirst(t *testing.T) {
	items := &memItems{rows: map[uint64]domain.ItemDetail{1: {Item: domain.Item{ID: 1, OwnerID: 9, CategoryID: 1, Name: "財布",
		Condition: domain.ConditionGood, Status: domain.ItemActive, AcceptOffers: true}}}}
	emb := &memEmbeddings{rows: map[domain.EmbedKind]map[uint64]domain.Embedding{}}
	fe := &fakeEmbedder{vecs: map[string][]float32{"財布": {1, 0}}}
	m := &memMatches{saved: map[uint64]domain.MatchJudgement{}, busyIDs: map[uint64]bool{}}
	uc := NewMatchUsecase(m, items, intentRows(nil), memCategories{}, nil, &fakeAI{}, 10, 5, 4).WithRecommend(fe, emb, 0, 0, 0)
	if err := uc.MatchItem(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if e, ok := emb.rows[domain.EmbedItem][1]; !ok || len(e.Vector) != 2 || e.Hash == "" {
		t.Errorf("item vector = %+v", emb.rows)
	}
}
