package mysql

import (
	"sync"
	"testing"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// 同時に進める交渉の数の上限（探しもの・出品ごと）が、同時に交渉を始めようとしても超えないことのテスト。
// 探しものの側（match_intent）と出品の側（match_item）の job は並んで動くので、StartNegotiation が同時に呼ばれる。

// startAll は、組み合わせの判定を先に保存してから、全部の StartNegotiation を同時に呼び、始まった数を返す。
func (w *world) startAll(pairs [][2]uint64, limits domain.MatchLimits) int {
	w.t.Helper()
	m := NewMatchRepository(w.db)
	cands := make([]domain.Candidate, len(pairs))
	for i, p := range pairs {
		id, err := m.SaveMatch(w.ctx, p[0], p[1], domain.MatchJudgement{Status: domain.MatchYes, UnconfirmedKeys: []string{}})
		if err != nil {
			w.t.Fatal(err)
		}
		cands[i] = domain.Candidate{MatchID: id, ItemID: p[0], IntentID: p[1]}
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	ready := make(chan struct{})
	for _, c := range cands {
		wg.Add(1)
		go func(c domain.Candidate) {
			defer wg.Done()
			<-ready
			_, res, err := m.StartNegotiation(w.ctx, c, 4, limits)
			if err != nil {
				w.t.Error(err)
				return
			}
			if res == domain.StartOK {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(c)
	}
	close(ready)
	wg.Wait()
	return ok
}

func TestMatchCap_ConcurrentStartsKeepIntentCap(t *testing.T) {
	w := newWorld(t)
	in := w.intent(w.user("buyer"), 5000)
	var pairs [][2]uint64
	for i := 0; i < 15; i++ {
		pairs = append(pairs, [2]uint64{w.item(w.user("seller"), 1000).ID, in.ID})
	}
	limits := domain.MatchLimits{PerIntent: 9, PerItem: 9}
	if got := w.startAll(pairs, limits); got != 9 {
		t.Fatalf("始まった交渉 = %d、9件まで", got)
	}
	if n := w.count(`SELECT `+openOfIntent("?"), in.ID); n != 9 {
		t.Fatalf("探しものの進行中の交渉 = %d、9件まで", n)
	}
}

func TestMatchCap_ConcurrentStartsKeepItemCap(t *testing.T) {
	w := newWorld(t)
	it := w.item(w.user("seller"), 1000)
	var pairs [][2]uint64
	for i := 0; i < 15; i++ {
		pairs = append(pairs, [2]uint64{it.ID, w.intent(w.user("buyer"), 5000).ID})
	}
	limits := domain.MatchLimits{PerIntent: 9, PerItem: 9}
	if got := w.startAll(pairs, limits); got != 9 {
		t.Fatalf("始まった交渉 = %d、9人まで", got)
	}
	if n := w.count(`SELECT `+openOfItem("?"), it.ID); n != 9 {
		t.Fatalf("出品の進行中の交渉 = %d、9人まで", n)
	}
}

// 両方の側から同時に始めても、どちらの上限も超えない（探しもの A と出品 X が、互いに相手を多く持つ形）。
func TestMatchCap_ConcurrentStartsFromBothSides(t *testing.T) {
	w := newWorld(t)
	a := w.intent(w.user("buyer"), 5000)
	x := w.item(w.user("seller"), 1000)
	pairs := [][2]uint64{{x.ID, a.ID}}
	for i := 0; i < 8; i++ {
		pairs = append(pairs, [2]uint64{w.item(w.user("seller"), 1000).ID, a.ID})
		pairs = append(pairs, [2]uint64{x.ID, w.intent(w.user("buyer"), 5000).ID})
	}
	limits := domain.MatchLimits{PerIntent: 5, PerItem: 5}
	w.startAll(pairs, limits)
	if n := w.count(`SELECT `+openOfIntent("?"), a.ID); n > 5 {
		t.Fatalf("探しものの進行中の交渉 = %d、5件まで", n)
	}
	if n := w.count(`SELECT `+openOfItem("?"), x.ID); n > 5 {
		t.Fatalf("出品の進行中の交渉 = %d、5人まで", n)
	}
}

// 不成立になった交渉は枠を空けるので、そのあと次の商品と交渉が始まる。
// 交渉の行は全部で上限＋1件になるが、進行中（running / agreed）は上限のまま（評価で「10件」に見えたのはこの形）。
func TestMatchCap_FailedNegotiationFreesSlot(t *testing.T) {
	w := newWorld(t)
	in := w.intent(w.user("buyer"), 5000)
	limits := domain.MatchLimits{PerIntent: 9, PerItem: 9}
	var first uint64
	for i := 0; i < 9; i++ {
		id, res := w.try(w.item(w.user("seller"), 1000), in, limits)
		if res != domain.StartOK {
			t.Fatalf("%d件目 = %v", i+1, res)
		}
		if i == 0 {
			first = id
		}
	}
	if _, res := w.try(w.item(w.user("seller"), 1000), in, limits); res != domain.StartIntentFull {
		t.Fatalf("10件目 = %v、枠が埋まっているはず", res)
	}
	if err := NewNegotiationRepository(w.db).Fail(w.ctx, first, "ルール違反の繰り返し"); err != nil {
		t.Fatal(err)
	}
	if _, res := w.try(w.item(w.user("seller"), 1000), in, limits); res != domain.StartOK {
		t.Fatalf("不成立のあと = %v、空いた枠で始まるはず", res)
	}
	all := w.count(`SELECT COUNT(*) FROM negotiations n JOIN matches m ON m.id = n.match_id WHERE m.purchase_intent_id = ?`, in.ID)
	if open := w.count(`SELECT `+openOfIntent("?"), in.ID); all != 10 || open != 9 {
		t.Fatalf("交渉 全部 %d・進行中 %d、全部10・進行中9のはず", all, open)
	}
}
