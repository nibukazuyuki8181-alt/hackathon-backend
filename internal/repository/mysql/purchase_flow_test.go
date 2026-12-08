package mysql

import (
	"errors"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// 購入の流れの見直し（12/8）のテスト。

// order は、出品者 seller の商品（下限5000）を、購入者が 6000 で買った取引を作る。shipDeadline は発送の期限。
func (w *world) order(shipDeadline time.Time) (orderID, negID uint64, it domain.Item, seller, buyer domain.User) {
	w.t.Helper()
	seller, buyer = w.user("seller"), w.ready(w.user("buyer"))
	it = w.item(seller, 5000)
	negID = w.start(it, w.intent(buyer, 9000))
	w.agree(negID, 6000)
	orderID, err := NewReviewRepository(w.db).Approve(w.ctx, negID, 6000, true, shipDeadline)
	if err != nil {
		w.t.Fatal(err)
	}
	return orderID, negID, it, seller, buyer
}

func (w *world) orderStatus(id uint64) (status string, requested bool) {
	w.t.Helper()
	var by *string
	if err := w.db.QueryRow(`SELECT status, cancel_requested_by FROM orders WHERE id = ?`, id).Scan(&status, &by); err != nil {
		w.t.Fatal(err)
	}
	return status, by != nil
}

func (w *world) itemState(id uint64) (status string, acceptOffers bool) {
	w.t.Helper()
	if err := w.db.QueryRow(`SELECT status, accept_offers FROM items WHERE id = ?`, id).Scan(&status, &acceptOffers); err != nil {
		w.t.Fatal(err)
	}
	return status, acceptOffers
}

// 取り消しの申請に、相手が3日たっても答えなければ、申請どおりに成立する（取引がいつまでも終わらないのを防ぐ）。
// 答えた申請（断った）は、成立させない。
func TestPurchaseFlow_UnansweredCancelSettlesAfter3Days(t *testing.T) {
	w := newWorld(t)
	tr := NewTradeRepository(w.db)
	orderID, _, it, seller, buyer := w.order(shipBy())
	if _, err := tr.RequestCancel(w.ctx, orderID, domain.SideSeller, domain.CancelOther, "在庫がなくなりました", time.Now()); err != nil {
		t.Fatal(err)
	}
	// 答えた（断った）申請は対象にならない
	answered, _, _, _, _ := w.order(shipBy())
	if _, err := tr.RequestCancel(w.ctx, answered, domain.SideBuyer, domain.CancelMistake, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := tr.RespondCancel(w.ctx, answered, domain.SideSeller, false); err != nil {
		t.Fatal(err)
	}

	if ids, err := tr.UnansweredCancels(w.ctx, time.Now(), 10); err != nil || len(ids) != 0 {
		t.Fatalf("before 3 days = %v %v, want none", ids, err)
	}
	later := time.Now().Add(domain.CancelAnswerWithin + time.Minute)
	ids, err := tr.UnansweredCancels(w.ctx, later, 10)
	if err != nil || len(ids) != 1 || ids[0] != orderID {
		t.Fatalf("after 3 days = %v %v, want [%d]", ids, err, orderID)
	}
	if ok, err := tr.SettleUnansweredCancel(w.ctx, orderID, later); err != nil || !ok {
		t.Fatalf("settle = %v %v", ok, err)
	}
	if st, _ := w.orderStatus(orderID); st != "cancelled" {
		t.Errorf("order = %s, want cancelled", st)
	}
	// 未発送の取り消しなので、商品はまた買い手を探す
	if st, accept := w.itemState(it.ID); st != "active" || !accept {
		t.Errorf("item = %s accept=%v, want active and accepting offers", st, accept)
	}
	for name, u := range map[string]domain.User{"seller": seller, "buyer": buyer} {
		if countOf(w.notes(u.ID), string(domain.NotifyCancelled)) != 1 {
			t.Errorf("%s notices = %v, want one cancelled", name, w.notes(u.ID))
		}
	}
	// 2回目は何もしない
	if ok, err := tr.SettleUnansweredCancel(w.ctx, orderID, later); err != nil || ok {
		t.Errorf("settle twice = %v %v", ok, err)
	}
	if st, requested := w.orderStatus(answered); st != "awaiting_shipment" || requested {
		t.Errorf("answered order = %s requested=%v", st, requested)
	}
}

// 購入者が発送の期限の前に申請し、答えのないまま期限を過ぎたら、期限切れの出口（相手の同意なしで成立）を使える。
// もう一度申請しても、見回りを待っても成立する。期限の前は、申請中の再申請は受け付けない。
func TestPurchaseFlow_PendingBuyerRequestAfterShipDeadline(t *testing.T) {
	w := newWorld(t)
	tr := NewTradeRepository(w.db)
	deadline := time.Now().Add(time.Hour)
	again, _, _, _, _ := w.order(deadline)
	swept, _, _, _, _ := w.order(deadline)
	for _, id := range []uint64{again, swept} {
		if immediate, err := tr.RequestCancel(w.ctx, id, domain.SideBuyer, domain.CancelNotShipped, "", time.Now()); err != nil || immediate {
			t.Fatalf("request before the deadline = %v %v, want pending", immediate, err)
		}
	}
	if _, err := tr.RequestCancel(w.ctx, again, domain.SideBuyer, domain.CancelNotShipped, "", time.Now()); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("second request before the deadline = %v, want conflict", err)
	}
	after := deadline.Add(time.Minute)
	if immediate, err := tr.RequestCancel(w.ctx, again, domain.SideBuyer, domain.CancelNotShipped, "", after); err != nil || !immediate {
		t.Fatalf("request again after the deadline = %v %v, want immediate", immediate, err)
	}
	if st, _ := w.orderStatus(again); st != "cancelled" {
		t.Errorf("order = %s, want cancelled", st)
	}
	ids, err := tr.UnansweredCancels(w.ctx, after, 10)
	if err != nil || len(ids) != 1 || ids[0] != swept {
		t.Fatalf("unanswered after the deadline = %v %v, want [%d]", ids, err, swept)
	}
	if ok, err := tr.SettleUnansweredCancel(w.ctx, swept, after); err != nil || !ok {
		t.Fatalf("settle = %v %v", ok, err)
	}
}

// 発送のあとに取り消しが成立したら、品物はまだ購入者の手元にあるので、商品は売却の打診を止めた状態で戻す（探し直さない）。
// 取り消しの申請が出ている間は、発送できない。
func TestPurchaseFlow_CancelAfterShippingKeepsItemPaused(t *testing.T) {
	w := newWorld(t)
	tr, rv := NewTradeRepository(w.db), NewReviewRepository(w.db)

	pending, _, _, seller, _ := w.order(shipBy())
	if _, err := tr.RequestCancel(w.ctx, pending, domain.SideBuyer, domain.CancelMistake, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := rv.Ship(w.ctx, pending, seller.ID, autoAt()); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("ship while a cancel request is pending = %v, want conflict", err)
	}
	if err := tr.RespondCancel(w.ctx, pending, domain.SideSeller, false); err != nil {
		t.Fatal(err)
	}
	if err := rv.Ship(w.ctx, pending, seller.ID, autoAt()); err != nil {
		t.Fatalf("ship after answering = %v", err)
	}

	orderID, _, it, seller2, _ := w.order(shipBy())
	if err := rv.Ship(w.ctx, orderID, seller2.ID, autoAt()); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.RequestCancel(w.ctx, orderID, domain.SideBuyer, domain.CancelNotAsDescribed, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	before := w.jobs(domain.JobMatchItem, it.ID)
	if err := tr.RespondCancel(w.ctx, orderID, domain.SideSeller, true); err != nil {
		t.Fatal(err)
	}
	if st, accept := w.itemState(it.ID); st != "active" || accept {
		t.Errorf("item = %s accept=%v, want active but not accepting offers", st, accept)
	}
	if w.jobs(domain.JobMatchItem, it.ID) != before {
		t.Error("a paused item must not search for buyers")
	}
}

// まとまる1手の金額が、いまの出品の下限に届かなければ（考えている間に出品者が下限を上げた）、記録せずに交渉を取り消す。
// 組み合わせは閉じない（新しい下限で判定し直し、もう一度交渉できる）。
func TestPurchaseFlow_AgreementBelowRaisedMinIsCancelled(t *testing.T) {
	w := newWorld(t)
	it := w.item(w.user("seller"), 5000)
	negID := w.start(it, w.intent(w.user("buyer"), 9000))
	r := NewNegotiationRepository(w.db)
	if err := r.Record(w.ctx, negID, domain.SideBuyer, 0, domain.Move{Action: domain.ActOffer, Price: 5500, Message: "この金額でお願いします"}, "v1",
		domain.Outcome{Status: domain.NegRunning, Round: 0, NextTurn: domain.SideSeller}); err != nil {
		t.Fatal(err)
	}
	// 出品者が下限を上げた（交渉係が古い下限で1手を考えている間に確定した、という形）
	if _, err := w.db.Exec(`UPDATE items SET min_price = 6000 WHERE id = ?`, it.ID); err != nil {
		t.Fatal(err)
	}
	p := uint32(5500)
	err := r.Record(w.ctx, negID, domain.SideSeller, 1, domain.Move{Action: domain.ActAccept, Price: p, Message: "お受けします"}, "v1",
		domain.Outcome{Status: domain.NegAgreed, Round: 1, Agreed: &p})
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("record = %v, want conflict", err)
	}
	if s := w.negStatus(negID); s != "cancelled" {
		t.Errorf("negotiation = %s, want cancelled", s)
	}
	if s := w.matchStatus(negID); s == "closed" {
		t.Error("the pair must stay open (it can be judged again with the new minimum)")
	}
	if n := w.count(`SELECT COUNT(*) FROM negotiation_messages WHERE negotiation_id = ? AND action = 'accept'`, negID); n != 0 {
		t.Errorf("the accept below the minimum must not be recorded: %d", n)
	}
}

// 送料の負担を変えたら、金額がまとまっていた交渉は取り消す（同じ金額でも購入者の負担が変わる）。相談中のものは続ける。
func TestPurchaseFlow_ShippingPayerChangeCancelsAgreed(t *testing.T) {
	w := newWorld(t)
	it := w.item(w.user("seller"), 5000)
	agreed := w.start(it, w.intent(w.user("b1"), 9000))
	talking := w.start(it, w.intent(w.user("b2"), 9000))
	w.agree(agreed, 6000)
	items := NewItemRepository(w.db)
	d, err := items.FindDetail(w.ctx, it.ID)
	if err != nil {
		t.Fatal(err)
	}
	payer := domain.PayerBuyer
	if err := items.Update(w.ctx, it.ID, d.Version, domain.ItemChanges{ShippingPayer: &payer}, false); err != nil {
		t.Fatal(err)
	}
	if s := w.negStatus(agreed); s != "cancelled" {
		t.Errorf("agreed negotiation = %s, want cancelled", s)
	}
	if s := w.negStatus(talking); s != "running" {
		t.Errorf("running negotiation = %s, want running", s)
	}
}

// 交渉し直しを、出品者には知らせない（まとまっていたことが伝わるので）。
// 交渉し直しの最中に商品がほかの人に売れたら、その購入者にも「売り切れ」を知らせる。
func TestPurchaseFlow_RedoIsSilentToSellerAndToldWhenSoldOut(t *testing.T) {
	w := newWorld(t)
	seller := w.user("seller")
	it := w.item(seller, 5000)
	b1, b2 := w.user("b1"), w.ready(w.user("b2"))
	n1 := w.start(it, w.intent(b1, 9000))
	n2 := w.start(it, w.intent(b2, 9000))
	w.agree(n1, 6000)
	w.agree(n2, 5800)
	before := w.notes(seller.ID)
	if err := NewNegotiationRepository(w.db).Redo(w.ctx, n1, domain.Instruction{Note: "もう少し安く"}); err != nil {
		t.Fatal(err)
	}
	if after := w.notes(seller.ID); len(after) != len(before) {
		t.Errorf("seller notices after a redo = %v, want unchanged %v", after, before)
	}
	if _, err := NewReviewRepository(w.db).Approve(w.ctx, n2, 5800, true, shipBy()); err != nil {
		t.Fatal(err)
	}
	if countOf(w.notes(b1.ID), string(domain.NotifySoldOut)) != 1 {
		t.Errorf("the buyer re-negotiating must be told the item sold out: %v", w.notes(b1.ID))
	}
}
