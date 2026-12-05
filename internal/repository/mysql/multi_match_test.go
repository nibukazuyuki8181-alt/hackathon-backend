package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// 複数の相手と同時にマッチング・交渉する（12/5 決定）のテスト。
// 1つの探しものに商品を3件まで並べ、1つの出品は複数の購入希望者と同時に交渉する。買えるのは、いちばん早く購入した人。

// world は、テスト用の出品・探しもの・交渉を作る道具。
type world struct {
	t   *testing.T
	db  *sql.DB
	ctx context.Context
	seq int
}

func newWorld(t *testing.T) *world {
	return &world{t: t, db: testDB(t), ctx: context.Background()}
}

func (w *world) user(name string) domain.User {
	w.t.Helper()
	w.seq++
	u, err := NewUserRepository(w.db).Create(w.ctx, domain.User{FirebaseUID: fmt.Sprintf("%s-%d", name, w.seq), Email: fmt.Sprintf("%s%d@x", name, w.seq),
		DisplayName: name, Role: domain.RoleUser})
	if err != nil {
		w.t.Fatal(err)
	}
	return u
}

// ready は、購入できるように住所と支払い方法を登録する。
func (w *world) ready(u domain.User) domain.User {
	w.t.Helper()
	tr := NewTradeRepository(w.db)
	if err := tr.SetAddress(w.ctx, u.ID, domain.Address{RecipientName: "買う人", PostalCode: "1130033", Prefecture: "東京都", City: "文京区", Street: "本郷7-3-1", Phone: "0312345678"}); err != nil {
		w.t.Fatal(err)
	}
	if err := tr.SetPayment(w.ctx, u.ID, domain.PayCard, "VISA ・・・・1234"); err != nil {
		w.t.Fatal(err)
	}
	return u
}

func (w *world) item(owner domain.User, min uint32) domain.Item {
	w.t.Helper()
	w.seq++
	img, err := NewItemImageRepository(w.db).Create(w.ctx, domain.ItemImage{OwnerID: owner.ID, ObjectName: fmt.Sprintf("mm/%d.jpg", w.seq), Kind: domain.ImageMain})
	if err != nil {
		w.t.Fatal(err)
	}
	it, err := NewItemRepository(w.db).Create(w.ctx, domain.Item{OwnerID: owner.ID, CategoryID: 106, Name: fmt.Sprintf("充電器%d", w.seq), Condition: domain.ConditionGood,
		MinPrice: &min, NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, AcceptOffers: true}, nil, []uint64{img.ID})
	if err != nil {
		w.t.Fatal(err)
	}
	return it
}

func (w *world) intent(buyer domain.User, max uint32) domain.Intent {
	w.t.Helper()
	in, err := NewIntentRepository(w.db).Create(w.ctx, domain.Intent{UserID: buyer.ID, OriginalText: "充電器がほしい", MaxPrice: max, NegotiationStyle: domain.StyleBalanced,
		Status: domain.IntentActive, Conditions: domain.IntentConditions{CategoryID: 105, DesiredCondition: domain.ConditionFair}})
	if err != nil {
		w.t.Fatal(err)
	}
	return in
}

// try は、一致の判定を保存して、交渉を始めようとする。
func (w *world) try(it domain.Item, in domain.Intent, limits domain.MatchLimits) (uint64, domain.StartResult) {
	w.t.Helper()
	m := NewMatchRepository(w.db)
	matchID, err := m.SaveMatch(w.ctx, it.ID, in.ID, domain.MatchJudgement{Status: domain.MatchYes, UnconfirmedKeys: []string{}})
	if err != nil {
		w.t.Fatal(err)
	}
	negID, res, err := m.StartNegotiation(w.ctx, domain.Candidate{MatchID: matchID, ItemID: it.ID, IntentID: in.ID}, 4, limits)
	if err != nil {
		w.t.Fatal(err)
	}
	return negID, res
}

// start は、交渉を始める（始められなければ失敗）。
func (w *world) start(it domain.Item, in domain.Intent) uint64 {
	w.t.Helper()
	negID, res := w.try(it, in, domain.MatchLimits{})
	if res != domain.StartOK {
		w.t.Fatalf("start item %d × intent %d = %v", it.ID, in.ID, res)
	}
	return negID
}

// agree は、購入者側の提示を出品者側が受け入れて、金額がまとまった状態にする。
func (w *world) agree(negID uint64, price uint32) {
	w.t.Helper()
	r := NewNegotiationRepository(w.db)
	if err := r.Record(w.ctx, negID, domain.SideBuyer, 0, domain.Move{Action: domain.ActOffer, Price: price, Message: "この金額でお願いします"}, "v1",
		domain.Outcome{Status: domain.NegRunning, Round: 0, NextTurn: domain.SideSeller}, nil); err != nil {
		w.t.Fatal(err)
	}
	exp := time.Now().Add(72 * time.Hour)
	if err := r.Record(w.ctx, negID, domain.SideSeller, 1, domain.Move{Action: domain.ActAccept, Price: price, Message: "お受けします"}, "v1",
		domain.Outcome{Status: domain.NegAgreed, Round: 1, Agreed: &price}, &exp); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) count(q string, args ...any) (n int) {
	w.t.Helper()
	if err := w.db.QueryRow(q, args...).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return
}

func (w *world) negStatus(id uint64) (s string) {
	w.t.Helper()
	if err := w.db.QueryRow(`SELECT status FROM negotiations WHERE id = ?`, id).Scan(&s); err != nil {
		w.t.Fatal(err)
	}
	return
}

func (w *world) matchStatus(negID uint64) (s string) {
	w.t.Helper()
	if err := w.db.QueryRow(`SELECT m.status FROM matches m JOIN negotiations n ON n.match_id = m.id WHERE n.id = ?`, negID).Scan(&s); err != nil {
		w.t.Fatal(err)
	}
	return
}

// notes は、その人に出たお知らせの種類（古い順）。
func (w *world) notes(userID uint64) []string {
	w.t.Helper()
	rows, err := w.db.Query(`SELECT type FROM notifications WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			w.t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func (w *world) jobs(typ domain.JobType, ref uint64) int {
	return w.count(`SELECT COUNT(*) FROM jobs WHERE type = ? AND ref_id = ?`, string(typ), ref)
}

func countOf(list []string, want string) (n int) {
	for _, s := range list {
		if s == want {
			n++
		}
	}
	return
}

// 1つの探しものには、商品を3件まで同時に並べる。4件目は枠が空くまで始めない。
// 1件を見送る・期限切れになると枠が空き、探しものと出品のそれぞれに「次の相手を探す」job が積まれて、次の候補との交渉が始まる。
func TestMultiMatch_IntentLinesUpThreeItems(t *testing.T) {
	w := newWorld(t)
	buyer := w.user("buyer")
	in := w.intent(buyer, 9000)
	var items []domain.Item
	for i := 0; i < 4; i++ {
		items = append(items, w.item(w.user("seller"), 5000))
	}
	negs := make([]uint64, 3)
	for i := 0; i < 3; i++ {
		negs[i] = w.start(items[i], in)
	}
	if _, res := w.try(items[3], in, domain.MatchLimits{}); res != domain.StartIntentFull {
		t.Fatalf("4th item = %v, want StartIntentFull (3 per intent)", res)
	}
	// 探しものも出品も、状態は募集中のまま（状態では排他しない）
	got, err := NewIntentRepository(w.db).Find(w.ctx, in.ID)
	if err != nil || got.Status != domain.IntentActive || len(got.Candidates) != 3 || got.NegotiatingCount() != 3 || got.MatchedCount() != 0 {
		t.Fatalf("intent = %s %+v %v", got.Status, got.Candidates, err)
	}
	// 「見つかりました」のお知らせは、最初の1件だけ（2件目・3件目では出さない）
	if n := countOf(w.notes(buyer.ID), string(domain.NotifyItemFound)); n != 1 {
		t.Errorf("item_found notices = %d, want 1", n)
	}
	// 枠が埋まった探しものは、ほかの出品の候補にも出てこない（判定の Gemini を呼ばないため）
	m := NewMatchRepository(w.db)
	if c, _ := m.CandidateIntents(w.ctx, items[3], []uint32{106, 105, 100}, 10, 3); len(c) != 0 {
		t.Errorf("a full intent must not be a candidate: %d", len(c))
	}

	// 2件の金額がまとまる。一覧・詳細には、まとまったもの → 相談中 の順に並び、金額・期限・写真はまとまったものにだけ入る
	w.agree(negs[0], 6000)
	w.agree(negs[1], 5500)
	got, _ = NewIntentRepository(w.db).Find(w.ctx, in.ID)
	if got.MatchedCount() != 2 || got.NegotiatingCount() != 1 || got.Candidates[2].Status != domain.NegRunning || got.Candidates[2].AgreedPrice != nil || got.Candidates[2].ExpiresAt != nil {
		t.Fatalf("candidates = %+v", got.Candidates)
	}
	for _, c := range got.Candidates[:2] {
		if c.Status != domain.NegAgreed || c.AgreedPrice == nil || c.ExpiresAt == nil || c.ItemImage == "" || c.ItemName == "" {
			t.Errorf("agreed candidate = %+v", c)
		}
	}
	list, _ := NewIntentRepository(w.db).ListByUser(w.ctx, buyer.ID)
	if len(list) != 1 || len(list[0].Candidates) != 3 || list[0].MatchedCount() != 2 {
		t.Errorf("list = %+v", list)
	}

	// 1件を見送ると枠が空き、探しものと、その出品のそれぞれに探し直しの job が積まれる。4件目と交渉を始められる
	beforeIntent, beforeItem := w.jobs(domain.JobMatchIntent, in.ID), w.jobs(domain.JobMatchItem, items[0].ID)
	if err := NewReviewRepository(w.db).Decline(w.ctx, negs[0]); err != nil {
		t.Fatal(err)
	}
	if w.jobs(domain.JobMatchIntent, in.ID) != beforeIntent+1 || w.jobs(domain.JobMatchItem, items[0].ID) != beforeItem+1 {
		t.Errorf("declining must enqueue a re-search for the intent and the item")
	}
	if w.matchStatus(negs[0]) != "closed" {
		t.Errorf("a declined pair must be closed")
	}
	fourth, res := w.try(items[3], in, domain.MatchLimits{})
	if res != domain.StartOK {
		t.Fatalf("after declining one, the 4th item should start: %v", res)
	}
	// 見送った組み合わせは、もう始まらない
	if _, res := w.try(items[0], in, domain.MatchLimits{}); res == domain.StartOK {
		t.Error("a declined pair must not start again")
	}

	// 期限切れでも同じように枠が空く
	beforeIntent = w.jobs(domain.JobMatchIntent, in.ID)
	if ok, _, err := NewReviewRepository(w.db).Expire(w.ctx, negs[1], time.Now().Add(100*time.Hour)); err != nil || !ok {
		t.Fatalf("expire = %v %v", ok, err)
	}
	if w.jobs(domain.JobMatchIntent, in.ID) != beforeIntent+1 {
		t.Errorf("expiry must enqueue a re-search for the intent")
	}
	if got, _ := NewIntentRepository(w.db).Find(w.ctx, in.ID); len(got.Candidates) != 2 || got.Status != domain.IntentActive {
		t.Errorf("after expiry: %s %+v", got.Status, got.Candidates)
	}
	_ = fourth
}

// 1つの出品は、複数の購入希望者と同時に交渉する（上限は設定値）。上限に達したら、次の人は枠が空くまで始めない。
// 出品者に出るお知らせは「買い手が見つかりました」が最初の1回だけ。金額がまとまっても、出品者には知らせない。
func TestMultiMatch_ItemNegotiatesWithSeveralBuyers(t *testing.T) {
	w := newWorld(t)
	seller := w.user("seller")
	it := w.item(seller, 5000)
	limits := domain.MatchLimits{PerIntent: 3, PerItem: 2}
	b1, b2, b3 := w.user("b1"), w.user("b2"), w.user("b3")
	in1, in2, in3 := w.intent(b1, 9000), w.intent(b2, 8000), w.intent(b3, 7000)
	n1, r1 := w.try(it, in1, limits)
	n2, r2 := w.try(it, in2, limits)
	if r1 != domain.StartOK || r2 != domain.StartOK {
		t.Fatalf("start = %v %v", r1, r2)
	}
	if _, res := w.try(it, in3, limits); res != domain.StartItemFull {
		t.Fatalf("3rd buyer = %v, want StartItemFull (limit 2)", res)
	}
	// 上限を上げると（既定は5人）、3人目とも始まる
	if _, res := w.try(it, in3, domain.MatchLimits{}); res != domain.StartOK {
		t.Fatalf("3rd buyer with the default limit = %v", res)
	}
	w.agree(n1, 6500)
	w.agree(n2, 5800)

	d, err := NewItemRepository(w.db).FindDetail(w.ctx, it.ID)
	if err != nil || d.Status != domain.ItemActive || d.NegotiatingCount != 1 || d.MatchedCount != 2 || d.NegotiationStatus != domain.NegAgreed {
		t.Fatalf("item = %s running=%d agreed=%d %v", d.Status, d.NegotiatingCount, d.MatchedCount, err)
	}
	list, _ := NewItemRepository(w.db).ListByOwner(w.ctx, seller.ID)
	if len(list) != 1 || list[0].NegotiatingCount != 1 || list[0].MatchedCount != 2 {
		t.Errorf("list = %+v", list)
	}
	// 枠が埋まった出品は、ほかの探しものの候補に出てこない
	m := NewMatchRepository(w.db)
	if c, _ := m.CandidateItems(w.ctx, w.intent(w.user("b4"), 9000), []uint32{105, 106, 107, 108, 109}, 10, 3); len(c) != 0 {
		t.Errorf("a full item must not be a candidate: %d", len(c))
	}
	// 出品者へのお知らせ: 「買い手が見つかりました」が1回だけ。金額がまとまったこと（agreed）は知らせない
	notes := w.notes(seller.ID)
	if len(notes) != 1 || notes[0] != string(domain.NotifyBuyerFound) {
		t.Errorf("seller notices = %v, want only one buyer_found", notes)
	}
	// 購入者には、今までどおり「金額がまとまりました」
	if countOf(w.notes(b1.ID), string(domain.NotifyAgreed)) != 1 || countOf(w.notes(b2.ID), string(domain.NotifyAgreed)) != 1 {
		t.Errorf("buyers must be told about the agreement: %v %v", w.notes(b1.ID), w.notes(b2.ID))
	}
	// 人数は、交渉の件数ではなく、購入者の重複を除いた数。同じ人（b1）が探しものをもう1つ持っていて、それも相談中でも、1人のまま
	extra := w.intent(b1, 9500)
	nExtra, res := w.try(it, extra, domain.MatchLimits{})
	if res != domain.StartOK {
		t.Fatalf("the same buyer's second intent = %v", res)
	}
	if d, _ := NewItemRepository(w.db).FindDetail(w.ctx, it.ID); d.NegotiatingCount != 2 || d.MatchedCount != 2 {
		t.Errorf("after the same buyer's second intent (talking): running=%d agreed=%d, want 2 people / 2 people", d.NegotiatingCount, d.MatchedCount)
	}
	w.agree(nExtra, 6600)
	if d, _ := NewItemRepository(w.db).FindDetail(w.ctx, it.ID); d.NegotiatingCount != 1 || d.MatchedCount != 2 {
		t.Errorf("the same buyer agreed twice: running=%d agreed=%d, want 1 person / 2 people (not 3)", d.NegotiatingCount, d.MatchedCount)
	}
	if list, _ := NewItemRepository(w.db).ListByOwner(w.ctx, seller.ID); len(list) != 1 || list[0].MatchedCount != 2 {
		t.Errorf("list counts people too: %+v", list)
	}
	// 交渉がまとまらなくても（見送り・不成立・期限切れ）、出品者には知らせない。ほかに相手が残っていなくても同じ
	if err := NewReviewRepository(w.db).Decline(w.ctx, n1); err != nil {
		t.Fatal(err)
	}
	if n := countOf(w.notes(seller.ID), string(domain.NotifyDeclined)); n != 0 {
		t.Errorf("the seller must not be told about each buyer: %v", w.notes(seller.ID))
	}
	if countOf(w.notes(b1.ID), string(domain.NotifyDeclined)) != 1 {
		t.Errorf("the buyer is told as before: %v", w.notes(b1.ID))
	}
}

// 買えるのは、いちばん早く購入した人。金額の高さは関係ない。
// 購入が確定したら、同じトランザクションで、同じ商品のほかの進行中の交渉を「売り切れ」で終える。
// 金額がまとまっていた購入者には「売り切れました」と知らせ、その探しものは次の候補を探す。二重には売れない。
func TestMultiMatch_FirstBuyerWins(t *testing.T) {
	w := newWorld(t)
	seller := w.user("seller")
	it := w.item(seller, 5000)
	high, low, talking := w.ready(w.user("high")), w.ready(w.user("low")), w.user("talking")
	inHigh, inLow, inTalking := w.intent(high, 9000), w.intent(low, 9000), w.intent(talking, 9000)
	nHigh, nLow, nTalking := w.start(it, inHigh), w.start(it, inLow), w.start(it, inTalking)
	w.agree(nHigh, 8000)
	w.agree(nLow, 5200)

	rv := NewReviewRepository(w.db)
	beforeHigh, beforeTalking := w.jobs(domain.JobMatchIntent, inHigh.ID), w.jobs(domain.JobMatchIntent, inTalking.ID)
	// 安いほうの人が先に購入する → その人が買える
	orderID, err := rv.Approve(w.ctx, nLow, 5200, true, shipBy())
	if err != nil || orderID == 0 {
		t.Fatalf("first buyer: %d %v", orderID, err)
	}
	var price int
	var buyerID uint64
	if err := w.db.QueryRow(`SELECT price, buyer_id FROM orders WHERE id = ?`, orderID).Scan(&price, &buyerID); err != nil || price != 5200 || buyerID != low.ID {
		t.Errorf("order = %d by %d, %v (the higher price must not win)", price, buyerID, err)
	}
	if d, _ := NewItemRepository(w.db).FindDetail(w.ctx, it.ID); d.Status != domain.ItemSold || d.OpenNegotiations() != 0 {
		t.Errorf("item = %s open=%d", d.Status, d.OpenNegotiations())
	}
	// ほかの進行中の交渉は終わり、組み合わせは閉じる（もうマッチングしない）
	for name, id := range map[string]uint64{"agreed": nHigh, "running": nTalking} {
		if w.negStatus(id) != "cancelled" || w.matchStatus(id) != "closed" {
			t.Errorf("%s negotiation = %s / %s", name, w.negStatus(id), w.matchStatus(id))
		}
	}
	if w.negStatus(nLow) != "completed" {
		t.Errorf("the buyer's negotiation = %s", w.negStatus(nLow))
	}
	// 終わった理由: 売り切れ（金額がまとまっていた人も、相談中だった人も）。買えた交渉には理由はない。一覧でも同じ
	negsRepo := NewNegotiationRepository(w.db)
	for name, id := range map[string]uint64{"agreed": nHigh, "running": nTalking} {
		if n, _ := negsRepo.Find(w.ctx, id); n.EndReason != domain.EndSoldOut {
			t.Errorf("%s negotiation end reason = %q, want sold_out", name, n.EndReason)
		}
	}
	if n, _ := negsRepo.Find(w.ctx, nLow); n.EndReason != "" {
		t.Errorf("the completed negotiation must have no end reason: %q", n.EndReason)
	}
	if list, _ := negsRepo.ListByUser(w.ctx, high.ID, 10); len(list) != 1 || list[0].EndReason != domain.EndSoldOut {
		t.Errorf("list = %+v", list)
	}
	// 金額がまとまっていた人には「売り切れました」。相談中だった人には知らせない。どちらの探しものも、次の候補を探す
	if countOf(w.notes(high.ID), string(domain.NotifySoldOut)) != 1 {
		t.Errorf("the buyer with an agreed price must get sold_out: %v", w.notes(high.ID))
	}
	if countOf(w.notes(talking.ID), string(domain.NotifySoldOut)) != 0 {
		t.Errorf("the buyer still talking gets no notice: %v", w.notes(talking.ID))
	}
	if w.jobs(domain.JobMatchIntent, inHigh.ID) != beforeHigh+1 || w.jobs(domain.JobMatchIntent, inTalking.ID) != beforeTalking+1 {
		t.Errorf("the other intents must search for the next candidate")
	}
	for _, in := range []domain.Intent{inHigh, inTalking} {
		if got, _ := NewIntentRepository(w.db).Find(w.ctx, in.ID); got.Status != domain.IntentActive || len(got.Candidates) != 0 {
			t.Errorf("other intent = %s %+v", got.Status, got.Candidates)
		}
	}
	// 出品者へのお知らせ: 買い手が見つかった（1回）と、売れた（1回）だけ。1人ずつの結果（まとまった・まとまらなかった）は出ない
	notes := w.notes(seller.ID)
	if len(notes) != 2 || notes[0] != string(domain.NotifyBuyerFound) || notes[1] != string(domain.NotifySold) {
		t.Errorf("seller notices = %v, want [buyer_found sold]", notes)
	}

	// あとから購入しようとした人は「売り切れ」。取引は1つだけ
	if _, err := rv.Approve(w.ctx, nHigh, 8000, true, shipBy()); !errors.Is(err, domain.ErrAlreadySold) {
		t.Errorf("second buyer: %v, want ErrAlreadySold", err)
	}
	// 買った本人がもう一度押したときは「売り切れ」ではなく、もう確認待ちではない
	if _, err := rv.Approve(w.ctx, nLow, 5200, true, shipBy()); !errors.Is(err, domain.ErrNotAgreed) {
		t.Errorf("the buyer pressing twice: %v, want ErrNotAgreed", err)
	}
	if n := w.count(`SELECT COUNT(*) FROM orders WHERE item_id = ?`, it.ID); n != 1 {
		t.Errorf("orders = %d, want 1", n)
	}
}

// 同時に2人（3人）が購入を押しても、買えるのは1人だけ。ほかの人は「売り切れ」のエラーになる（デッドロックなどの別のエラーにならない）。
func TestMultiMatch_ConcurrentPurchaseSellsOnce(t *testing.T) {
	w := newWorld(t)
	rv := NewReviewRepository(w.db)
	for round := 0; round < 6; round++ {
		it := w.item(w.user("seller"), 5000)
		const buyers = 3
		negs := make([]uint64, buyers)
		for i := range negs {
			negs[i] = w.start(it, w.intent(w.ready(w.user("buyer")), 9000))
			w.agree(negs[i], uint32(6000+100*i))
		}
		errs := make([]error, buyers)
		var wg sync.WaitGroup
		begin := make(chan struct{})
		for i := range negs {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-begin
				_, errs[i] = rv.Approve(context.Background(), negs[i], uint32(6000+100*i), true, shipBy())
			}(i)
		}
		close(begin)
		wg.Wait()
		won := 0
		for i, err := range errs {
			switch {
			case err == nil:
				won++
			case !errors.Is(err, domain.ErrAlreadySold):
				t.Errorf("round %d buyer %d: %v, want nil or ErrAlreadySold", round, i, err)
			}
		}
		if won != 1 {
			t.Errorf("round %d: %d buyers succeeded, want exactly 1", round, won)
		}
		if n := w.count(`SELECT COUNT(*) FROM orders WHERE item_id = ?`, it.ID); n != 1 {
			t.Errorf("round %d: orders = %d, want 1", round, n)
		}
		if n := w.count(`SELECT COUNT(*) FROM negotiations WHERE item_id = ? AND status IN ('running','agreed')`, it.ID); n != 0 {
			t.Errorf("round %d: %d negotiations are still open after the sale", round, n)
		}
	}
}

// 1つの探しものに並んだ商品のうち、1つを買ったら、ほかの進行中の交渉を終える（1つの探しもので買うのは1つ）。
// ほかの商品は、募集を続ける（空いた枠で、ほかの相手を探す）。同じ探しもので、同時に2つは買えない。
func TestMultiMatch_BuyingOneEndsTheBuyersOtherCandidates(t *testing.T) {
	w := newWorld(t)
	buyer := w.ready(w.user("buyer"))
	in := w.intent(buyer, 9000)
	s1, s2, s3 := w.user("s1"), w.user("s2"), w.user("s3")
	it1, it2, it3 := w.item(s1, 5000), w.item(s2, 5000), w.item(s3, 5000)
	n1, n2, n3 := w.start(it1, in), w.start(it2, in), w.start(it3, in)
	w.agree(n1, 6000)
	w.agree(n2, 5500)
	// it3 には、ほかの購入希望者もいる
	other := w.start(it3, w.intent(w.user("other"), 9000))

	before2, before3 := w.jobs(domain.JobMatchItem, it2.ID), w.jobs(domain.JobMatchItem, it3.ID)
	rv := NewReviewRepository(w.db)
	if _, err := rv.Approve(w.ctx, n1, 6000, true, shipBy()); err != nil {
		t.Fatal(err)
	}
	if got, _ := NewIntentRepository(w.db).Find(w.ctx, in.ID); got.Status != domain.IntentFulfilled || len(got.Candidates) != 0 {
		t.Errorf("intent = %s %+v", got.Status, got.Candidates)
	}
	for _, id := range []uint64{n2, n3} {
		if w.negStatus(id) != "cancelled" || w.matchStatus(id) != "closed" {
			t.Errorf("the buyer's other negotiation %d = %s / %s", id, w.negStatus(id), w.matchStatus(id))
		}
	}
	// ほかの商品は募集中のまま。空いた枠で相手を探し直す。ほかの購入希望者との交渉はそのまま
	for _, it := range []domain.Item{it2, it3} {
		if d, _ := NewItemRepository(w.db).FindDetail(w.ctx, it.ID); d.Status != domain.ItemActive || !d.AcceptOffers {
			t.Errorf("other item %d = %s", it.ID, d.Status)
		}
	}
	if w.jobs(domain.JobMatchItem, it2.ID) != before2+1 || w.jobs(domain.JobMatchItem, it3.ID) != before3+1 {
		t.Errorf("the other items must search for another buyer")
	}
	if w.negStatus(other) != "running" {
		t.Errorf("another buyer's negotiation on the other item = %s", w.negStatus(other))
	}
	// ほかの商品の出品者には、何も知らせない（金額がまとまったこと自体を知らないので、「まとまりませんでした」は唐突）。
	// 相手がいなくなった s2 にも、まだ相手がいる s3 にも、最初の「買い手が見つかりました」しか出ていない
	for name, s := range map[string]domain.User{"s2": s2, "s3": s3} {
		if got := w.notes(s.ID); len(got) != 1 || got[0] != string(domain.NotifyBuyerFound) {
			t.Errorf("seller %s notices = %v, want only buyer_found", name, got)
		}
	}
	// 終わった理由: 買った探しもののほかの候補は bought_other。購入者があとから開いたときに区別できる
	for _, id := range []uint64{n2, n3} {
		if n, _ := NewNegotiationRepository(w.db).Find(w.ctx, id); n.EndReason != domain.EndBoughtOther {
			t.Errorf("negotiation %d end reason = %q, want bought_other", id, n.EndReason)
		}
	}
	// 同じ探しもので、もう1つは買えない
	if _, err := rv.Approve(w.ctx, n2, 5500, true, shipBy()); !errors.Is(err, domain.ErrNotAgreed) {
		t.Errorf("buying a second item for the same intent: %v, want ErrNotAgreed", err)
	}
	if n := w.count(`SELECT COUNT(*) FROM orders WHERE buyer_id = ?`, buyer.ID); n != 1 {
		t.Errorf("orders = %d, want 1", n)
	}
}

// 出品者が出品を変えたとき（金額を相談中でも変えられる）:
//   - 「これ以上なら売る」を下げた → 何も取り消さない
//   - 「これ以上なら売る」を上げた → まとまっていた金額が届かない交渉だけ取り消す（その購入者に知らせる）。相談中は続く
//   - 内容（説明など）を変えた・売るのを止めた → すべて取り消す
//
// 取り消した組み合わせは閉じない: 判定し直して、同じ相手と、同じ交渉を最初からやり直せる。
func TestMultiMatch_SellerEditsWhileNegotiating(t *testing.T) {
	w := newWorld(t)
	seller := w.user("seller")
	it := w.item(seller, 5000)
	bA, bB, bC := w.user("a"), w.user("b"), w.user("c")
	inA, inB, inC := w.intent(bA, 9000), w.intent(bB, 9000), w.intent(bC, 9000)
	nA, nB, nC := w.start(it, inA), w.start(it, inB), w.start(it, inC)
	w.agree(nA, 5500)
	w.agree(nB, 7000)
	items := NewItemRepository(w.db)
	update := func(ch domain.ItemChanges, rematch bool) {
		t.Helper()
		d, err := items.FindDetail(w.ctx, it.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := items.Update(w.ctx, it.ID, d.Version, ch, rematch); err != nil {
			t.Fatal(err)
		}
	}

	// 下げた: 何も変わらない
	update(domain.ItemChanges{MinPrice: u32(4000)}, true)
	if w.negStatus(nA) != "agreed" || w.negStatus(nB) != "agreed" || w.negStatus(nC) != "running" {
		t.Fatalf("lowering the price must not end anything: %s %s %s", w.negStatus(nA), w.negStatus(nB), w.negStatus(nC))
	}

	// 上げた（6000）: 5500 でまとまっていた A だけ取り消す。7000 の B と、相談中の C は続く
	beforeA := w.jobs(domain.JobMatchIntent, inA.ID)
	update(domain.ItemChanges{MinPrice: u32(6000)}, true)
	if w.negStatus(nA) != "cancelled" || w.negStatus(nB) != "agreed" || w.negStatus(nC) != "running" {
		t.Fatalf("raising the price: %s %s %s", w.negStatus(nA), w.negStatus(nB), w.negStatus(nC))
	}
	if countOf(w.notes(bA.ID), string(domain.NotifyFailed)) != 1 || countOf(w.notes(bB.ID), string(domain.NotifyFailed)) != 0 {
		t.Errorf("only the buyer who lost the agreement is told: a=%v b=%v", w.notes(bA.ID), w.notes(bB.ID))
	}
	if w.jobs(domain.JobMatchIntent, inA.ID) != beforeA+1 {
		t.Errorf("the buyer's intent must search again")
	}
	// 取り消した組み合わせは閉じていない。候補に戻り、前の判定は使い直さず（判定し直す）、同じ交渉を最初からやり直す
	m := NewMatchRepository(w.db)
	if w.matchStatus(nA) == "closed" {
		t.Fatal("a pair cancelled by an edit must stay open")
	}
	if n, _ := NewNegotiationRepository(w.db).Find(w.ctx, nA); n.EndReason != domain.EndChanged {
		t.Errorf("end reason after the seller's edit = %q, want changed", n.EndReason)
	}
	cands, err := m.CandidateIntents(w.ctx, it, []uint32{106, 105, 100}, 10, 3)
	if err != nil || len(cands) != 1 || cands[0].ID != inA.ID {
		t.Fatalf("candidates after the edit = %+v %v (the suspended pair should come back)", cands, err)
	}
	if _, ok, _ := m.StoredJudgement(w.ctx, it.ID, inA.ID); ok {
		t.Error("the old judgement of a suspended pair must not be reused")
	}
	msgsBefore := w.count(`SELECT COUNT(*) FROM negotiation_messages WHERE negotiation_id = ?`, nA)
	again, res := w.try(it, inA, domain.MatchLimits{})
	if res != domain.StartOK || again != nA {
		t.Fatalf("restart = %d %v, want the same negotiation %d", again, res, nA)
	}
	// やり直した交渉の1手の job は、1本だけ（取り消す前の job が残って2本にならない）
	if n := w.count(`SELECT COUNT(*) FROM jobs WHERE type = 'negotiate_turn' AND ref_id = ? AND status = 'pending'`, nA); n != 1 {
		t.Errorf("pending turn jobs for the restarted negotiation = %d, want 1", n)
	}
	n, _ := NewNegotiationRepository(w.db).Find(w.ctx, nA)
	if n.Status != domain.NegRunning || n.Round != 0 || n.NextTurn != domain.SideBuyer || n.AgreedPrice != nil || n.ExpiresAt != nil || len(n.Messages) != 0 || msgsBefore == 0 || n.EndReason != "" {
		t.Errorf("restarted negotiation = %+v (messages before %d)", n, msgsBefore)
	}
	// 判定し直して「不一致」になった組み合わせは、候補から外れる
	nA2 := nA
	update(domain.ItemChanges{AcceptOffers: boolPtr(false)}, false) // 売るのを止めた: すべて取り消す
	for _, id := range []uint64{nA2, nB, nC} {
		if w.negStatus(id) != "cancelled" || w.matchStatus(id) == "closed" {
			t.Errorf("stopping offers: negotiation %d = %s / %s", id, w.negStatus(id), w.matchStatus(id))
		}
	}
	if countOf(w.notes(bB.ID), string(domain.NotifyFailed)) != 1 || countOf(w.notes(bC.ID), string(domain.NotifyFailed)) != 0 {
		t.Errorf("agreed buyers are told, buyers still talking are not: b=%v c=%v", w.notes(bB.ID), w.notes(bC.ID))
	}
	if d, _ := items.FindDetail(w.ctx, it.ID); d.OpenNegotiations() != 0 || d.Status != domain.ItemActive {
		t.Errorf("item after stopping = %s open=%d", d.Status, d.OpenNegotiations())
	}
	// 止めている間は始まらない。再開すると、また始められる
	if _, res := w.try(it, inB, domain.MatchLimits{}); res != domain.StartUnavailable {
		t.Errorf("while stopped = %v", res)
	}
	update(domain.ItemChanges{AcceptOffers: boolPtr(true)}, true)
	if id, res := w.try(it, inB, domain.MatchLimits{}); res != domain.StartOK || id != nB {
		t.Errorf("after resuming = %d %v", id, res)
	}
	if _, err := m.SaveMatch(w.ctx, it.ID, inC.ID, domain.MatchJudgement{Status: domain.MatchNo, UnconfirmedKeys: []string{}}); err != nil {
		t.Fatal(err)
	}
	if w.matchStatus(nC) != "no_match" {
		t.Errorf("a suspended pair must take the new judgement: %s", w.matchStatus(nC))
	}
	var matchC uint64
	if err := w.db.QueryRow(`SELECT match_id FROM negotiations WHERE id = ?`, nC).Scan(&matchC); err != nil {
		t.Fatal(err)
	}
	if _, res, err := m.StartNegotiation(w.ctx, domain.Candidate{MatchID: matchC, ItemID: it.ID, IntentID: inC.ID}, 4, domain.MatchLimits{}); err != nil || res != domain.StartUnavailable {
		t.Errorf("a pair judged no_match must not restart: %v %v", res, err)
	}
	if c, _ := m.CandidateIntents(w.ctx, it, []uint32{106, 105, 100}, 10, 3); len(c) != 1 || c[0].ID != inA.ID {
		t.Errorf("candidates = %+v, want only the still-suspended pair A (B is negotiating, C is no_match)", c)
	}

	// 内容（説明）を変えた: 進行中の交渉をすべて取り消す
	desc := "箱あり。ケーブル付き"
	update(domain.ItemChanges{Description: &desc}, true)
	if w.negStatus(nB) != "cancelled" {
		t.Errorf("content edit must cancel the open negotiations: %s", w.negStatus(nB))
	}
	// 判定し直しで「不一致」になっていた組み合わせも、内容が変わったので、もう一度判定できる
	if w.matchStatus(nC) != "possible" {
		t.Errorf("after a content edit, a suspended no_match pair must be judged again: %s", w.matchStatus(nC))
	}
}

func boolPtr(b bool) *bool { return &b }

// 購入者が探しものを変えたとき（候補が並んでいても変えられる）:
//   - 「これ以下なら買う」を下げた → まとまっていた金額が超える交渉だけ取り消す。相談中は続く。上げたときは何も取り消さない
//   - 条件を変えた・探すのを止めた → すべて取り消す（相手の商品は、空いた枠でほかの相手を探す）
//
// 出品者には、1人ずつの結果は知らせない（ほかに相手がいなくなったときも、ここでは知らせない）。
func TestMultiMatch_BuyerEditsWhileNegotiating(t *testing.T) {
	w := newWorld(t)
	buyer := w.user("buyer")
	in := w.intent(buyer, 9000)
	s1, s2, s3 := w.user("s1"), w.user("s2"), w.user("s3")
	it1, it2, it3 := w.item(s1, 5000), w.item(s2, 5000), w.item(s3, 5000)
	n1, n2, n3 := w.start(it1, in), w.start(it2, in), w.start(it3, in)
	w.agree(n1, 8000)
	w.agree(n2, 6000)
	intents := NewIntentRepository(w.db)

	if err := intents.Update(w.ctx, in.ID, domain.IntentChanges{MaxPrice: u32(9500)}, true); err != nil {
		t.Fatal(err)
	}
	if w.negStatus(n1) != "agreed" || w.negStatus(n2) != "agreed" || w.negStatus(n3) != "running" {
		t.Fatalf("raising the limit must not end anything")
	}
	before1 := w.jobs(domain.JobMatchItem, it1.ID)
	if err := intents.Update(w.ctx, in.ID, domain.IntentChanges{MaxPrice: u32(7000)}, true); err != nil {
		t.Fatal(err)
	}
	if w.negStatus(n1) != "cancelled" || w.negStatus(n2) != "agreed" || w.negStatus(n3) != "running" {
		t.Fatalf("lowering the limit: %s %s %s", w.negStatus(n1), w.negStatus(n2), w.negStatus(n3))
	}
	if w.matchStatus(n1) == "closed" || w.jobs(domain.JobMatchItem, it1.ID) != before1+1 {
		t.Errorf("the pair stays open and the item searches again")
	}
	if got, _ := intents.Find(w.ctx, in.ID); got.MatchedCount() != 1 || got.NegotiatingCount() != 1 || got.MaxPrice != 7000 {
		t.Errorf("intent = %+v", got)
	}

	// 探すのを止めた: すべて取り消す。再開すると、同じ商品とも、もう一度交渉できる
	if err := intents.Update(w.ctx, in.ID, domain.IntentChanges{Paused: boolPtr(true)}, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := intents.Find(w.ctx, in.ID); got.Status != domain.IntentPaused || len(got.Candidates) != 0 {
		t.Fatalf("paused intent = %s %+v", got.Status, got.Candidates)
	}
	if _, res := w.try(it2, in, domain.MatchLimits{}); res != domain.StartUnavailable {
		t.Errorf("while paused = %v", res)
	}
	if err := intents.Update(w.ctx, in.ID, domain.IntentChanges{Paused: boolPtr(false)}, true); err != nil {
		t.Fatal(err)
	}
	if id, res := w.try(it2, in, domain.MatchLimits{}); res != domain.StartOK || id != n2 {
		t.Errorf("after resuming = %d %v", id, res)
	}

	// 条件を変えた: すべて取り消す
	cond := domain.IntentConditions{CategoryID: 105, DesiredCondition: domain.ConditionGood}
	if err := intents.Update(w.ctx, in.ID, domain.IntentChanges{Conditions: &cond}, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := intents.Find(w.ctx, in.ID); len(got.Candidates) != 0 || got.Status != domain.IntentActive {
		t.Errorf("after changing the conditions = %s %+v", got.Status, got.Candidates)
	}
	// 出品者には、まとまった・まとまらなかった、のどちらも知らせていない（最初の「買い手が見つかりました」だけ）
	for _, s := range []domain.User{s1, s2, s3} {
		for _, typ := range w.notes(s.ID) {
			if typ != string(domain.NotifyBuyerFound) {
				t.Errorf("seller %d got %q", s.ID, typ)
			}
		}
	}
}

// 出品者に出るお知らせ（＝メールの元）には、金額がまとまったこと（agreed）がない。メールの文にも金額は入らない。
func TestMultiMatch_SellerIsNeverToldThePrices(t *testing.T) {
	w := newWorld(t)
	seller := w.user("seller")
	it := w.item(seller, 5000)
	b1, b2 := w.ready(w.user("b1")), w.user("b2")
	n1, n2 := w.start(it, w.intent(b1, 9000)), w.start(it, w.intent(b2, 9000))
	w.agree(n1, 6100)
	w.agree(n2, 7300)
	// 交渉し直し・期限切れも経由する
	if err := NewNegotiationRepository(w.db).Redo(w.ctx, n2, domain.Instruction{TargetPrice: u32(6800)}); err != nil {
		t.Fatal(err)
	}
	if _, err := NewReviewRepository(w.db).Approve(w.ctx, n1, 6100, true, shipBy()); err != nil {
		t.Fatal(err)
	}
	rows, err := w.db.Query(`SELECT type FROM notifications WHERE user_id = ?`, seller.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var typ string
		if err := rows.Scan(&typ); err != nil {
			t.Fatal(err)
		}
		if typ == string(domain.NotifyAgreed) || typ == string(domain.NotifySoldOut) {
			t.Errorf("the seller must not get %q", typ)
		}
		for _, lang := range []domain.Lang{domain.LangJa, domain.LangEn} {
			mail := domain.MailFor(domain.NotificationType(typ), "https://app.example/x", lang)
			for _, price := range []string{"6100", "6,100", "7300", "7,300", "6800", "6,800"} {
				if strings.Contains(mail.Subject+mail.Body, price) {
					t.Errorf("mail for %q contains a price: %s", typ, mail.Body)
				}
			}
		}
	}
}

// 前の版で「negotiating」になっていた出品・探しものは、マイグレーションで募集中に戻る（ENUM の値は残っている）。
func TestMultiMatch_MigrationKeepsEnumButUnused(t *testing.T) {
	w := newWorld(t)
	it := w.item(w.user("seller"), 5000)
	in := w.intent(w.user("buyer"), 9000)
	// 値そのものは、まだ入れられる（古い版へ戻すときのため）。新しい版は、入れない
	if _, err := w.db.Exec(`UPDATE items SET status = 'negotiating' WHERE id = ?`, it.ID); err != nil {
		t.Fatalf("the enum value must remain: %v", err)
	}
	if _, err := w.db.Exec(`UPDATE items SET status = 'active' WHERE id = ?`, it.ID); err != nil {
		t.Fatal(err)
	}
	w.start(it, in)
	if n := w.count(`SELECT (SELECT COUNT(*) FROM items WHERE status = 'negotiating') + (SELECT COUNT(*) FROM purchase_intents WHERE status = 'negotiating')`); n != 0 {
		t.Errorf("%d rows are in the negotiating state; the state must not be used any more", n)
	}
}
