package usecase

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

type memNegs struct {
	n        domain.Negotiation
	recorded []domain.Move
	out      []domain.Outcome
	failed   string
	redoUsed bool
	instr    *domain.Instruction
}

func (m *memNegs) Find(context.Context, uint64) (domain.Negotiation, error) { return m.n, nil }
func (m *memNegs) Record(_ context.Context, _ uint64, side domain.Side, seen int, mv domain.Move, _ string, out domain.Outcome, _ *time.Time) error {
	if seen != len(m.n.Messages) {
		return domain.ErrConflict
	}
	m.recorded = append(m.recorded, mv)
	m.out = append(m.out, out)
	m.n.Messages = append(m.n.Messages, domain.NegotiationMessage{Side: side, Move: mv})
	m.n.Status, m.n.Round, m.n.NextTurn = out.Status, out.Round, out.NextTurn
	return nil
}
func (m *memNegs) Fail(_ context.Context, _ uint64, reason string) error {
	m.failed = reason
	m.n.Status = domain.NegFailed
	return nil
}
func (m *memNegs) ListByUser(context.Context, uint64, int) ([]domain.Negotiation, error) {
	return nil, nil
}
func (m *memNegs) Redo(_ context.Context, _ uint64, in domain.Instruction) error {
	if m.n.Status != domain.NegAgreed || m.redoUsed {
		return domain.ErrConflict
	}
	m.redoUsed = true
	m.instr = &in
	m.n.Status, m.n.NextTurn, m.n.MaxRounds = domain.NegRunning, domain.SideBuyer, m.n.MaxRounds+domain.RedoExtraRounds
	return nil
}
func (m *memNegs) LatestInstruction(context.Context, uint64, domain.Side) (*domain.Instruction, error) {
	return m.instr, nil
}
func (m *memNegs) RedoUsed(context.Context, uint64) (bool, error) { return m.redoUsed, nil }

// memReviews は、購入（購入者の承認）の記録だけを持つ。
type memReviews struct {
	approved []uint32 // 承認のときに渡された expected_price
	profile  []bool   // 住所・支払い方法を求めたか
	err      error
	declined int
	shipped  []uint64
	order    domain.Order
	expires  *time.Time // 確認待ちの期限（nil なら、もう確認待ちではない）
	expired  []uint64
	// 購入のときに決めた発送の期限と、発送のときに決めた自動完了の日時
	shipDeadline, autoCompleteAt time.Time
}

func (m *memReviews) Approve(_ context.Context, _ uint64, expected uint32, requireProfile bool, shipDeadline time.Time) (uint64, error) {
	if m.err != nil {
		return 0, m.err
	}
	m.shipDeadline = shipDeadline
	m.approved, m.profile = append(m.approved, expected), append(m.profile, requireProfile)
	return 12, nil
}
func (m *memReviews) Decline(context.Context, uint64) error { m.declined++; return nil }
func (m *memReviews) Expire(_ context.Context, id uint64, now time.Time) (bool, *time.Time, error) {
	if m.expires == nil {
		return false, nil, nil // もう確認待ちではない
	}
	if m.expires.After(now) {
		return false, m.expires, nil
	}
	m.expired = append(m.expired, id)
	m.expires = nil
	return true, nil, nil
}
func (m *memReviews) OverdueAgreed(_ context.Context, now time.Time, _ int) ([]uint64, error) {
	if m.expires != nil && !m.expires.After(now) {
		return []uint64{9}, nil
	}
	return nil, nil
}
func (m *memReviews) Approvals(context.Context, uint64) (bool, bool, []string, error) {
	return false, true, nil, nil
}
func (m *memReviews) ListOrders(context.Context, uint64) ([]domain.Order, error) { return nil, nil }
func (m *memReviews) Ship(_ context.Context, orderID, _ uint64, autoCompleteAt time.Time) error {
	m.shipped = append(m.shipped, orderID)
	m.autoCompleteAt = autoCompleteAt
	return nil
}
func (m *memReviews) FindOrderByNegotiation(context.Context, uint64) (domain.Order, error) {
	if m.order.ID == 0 {
		return m.order, domain.ErrNotFound
	}
	return m.order, nil
}

type scriptAgents struct {
	buyer, seller []domain.Move
	errs          int
	busy          bool // errs の失敗を「AI が混んでいる」にする
	config        bool // errs の失敗を「設定の誤り」にする
	seen          []domain.BuyerView
}

func (s *scriptAgents) BuyerMove(_ context.Context, v domain.BuyerView) (domain.Move, string, error) {
	s.seen = append(s.seen, v)
	if s.errs > 0 {
		s.errs--
		if s.busy {
			return domain.Move{}, "", domain.ErrAIBusy
		}
		if s.config {
			return domain.Move{}, "", fmt.Errorf("%w: gemini status 404", domain.ErrAIConfig)
		}
		return domain.Move{}, "", errors.New("gemini down")
	}
	mv := s.buyer[0]
	s.buyer = s.buyer[1:]
	return mv, "b.v1", nil
}
func (s *scriptAgents) SellerMove(_ context.Context, _ domain.SellerView) (domain.Move, string, error) {
	mv := s.seller[0]
	s.seller = s.seller[1:]
	return mv, "s.v1", nil
}

func setupNeg(agents *scriptAgents) (*NegotiationUsecase, *memNegs) {
	min := uint32(5000)
	items := &memItems{rows: map[uint64]domain.ItemDetail{1: {Item: domain.Item{ID: 1, CategoryID: 1, MinPrice: &min, NegotiationStyle: domain.StyleBalanced}}}}
	intents := &memIntents{rows: map[uint64]domain.Intent{2: {ID: 2, MaxPrice: 7000, NegotiationStyle: domain.StyleBalanced}}}
	negs := &memNegs{n: domain.Negotiation{ID: 9, ItemID: 1, IntentID: 2, BuyerID: 100, SellerID: 200, Status: domain.NegRunning, MaxRounds: 4, NextTurn: domain.SideBuyer}}
	return NewNegotiationUsecase(negs, items, intents, memCategories{}, agents, 72*time.Hour, time.Now), negs
}

const okMsg = "状態が良さそうなので、この金額でお願いします。"

func TestTurn_RetryOnViolationThenRecord(t *testing.T) {
	agents := &scriptAgents{buyer: []domain.Move{
		{Action: domain.ActOffer, Price: 4500, Message: "4500円でどうですか"}, // 発言に金額 → やり直し
		{Action: domain.ActOffer, Price: 4500, Message: okMsg},
	}}
	uc, negs := setupNeg(agents)
	if err := uc.Turn(context.Background(), 9); err != nil {
		t.Fatal(err)
	}
	if len(negs.recorded) != 1 || negs.recorded[0].Price != 4500 || negs.out[0].NextTurn != domain.SideSeller {
		t.Fatalf("recorded = %+v %+v", negs.recorded, negs.out)
	}
	if agents.seen[1].Feedback == "" {
		t.Error("second attempt should get the referee's reason")
	}
	if agents.seen[0].MaxPrice != 7000 {
		t.Error("buyer view should have its own max price")
	}
}

func TestTurn_FailsAfterRepeatedViolation(t *testing.T) {
	bad := domain.Move{Action: domain.ActOffer, Price: 9000, Message: okMsg} // 上限超え
	uc, negs := setupNeg(&scriptAgents{buyer: []domain.Move{bad, bad}})
	if err := uc.Turn(context.Background(), 9); err != nil {
		t.Fatal(err)
	}
	if negs.failed == "" || len(negs.recorded) != 0 {
		t.Errorf("should fail: %q %+v", negs.failed, negs.recorded)
	}
}

func TestTurn_FailsAfterRepeatedAIError(t *testing.T) {
	uc, negs := setupNeg(&scriptAgents{errs: 2})
	if err := uc.Turn(context.Background(), 9); err != nil {
		t.Fatal(err)
	}
	if negs.failed == "" {
		t.Error("should fail after two AI errors")
	}
}

func TestTurn_AIBusyPostponesInsteadOfFailing(t *testing.T) {
	uc, negs := setupNeg(&scriptAgents{errs: 1, busy: true, buyer: []domain.Move{{Action: domain.ActOffer, Price: 4500, Message: okMsg}}})
	if err := uc.Turn(context.Background(), 9); !errors.Is(err, domain.ErrAIBusy) {
		t.Fatalf("err = %v", err)
	}
	if negs.failed != "" || negs.n.Status != domain.NegRunning {
		t.Fatalf("busy AI must not fail the negotiation: %q", negs.failed)
	}
	if err := uc.Turn(context.Background(), 9); err != nil || len(negs.recorded) != 1 {
		t.Errorf("retry = %v %+v", err, negs.recorded)
	}
}

func TestTurn_AgreeSetsExpiry(t *testing.T) {
	uc, negs := setupNeg(&scriptAgents{
		buyer:  []domain.Move{{Action: domain.ActOffer, Price: 4500, Message: okMsg}},
		seller: []domain.Move{{Action: domain.ActCounter, Price: 6000, Message: okMsg}},
	})
	ctx := context.Background()
	_ = uc.Turn(ctx, 9)
	_ = uc.Turn(ctx, 9)
	agents := uc.agents.(*scriptAgents)
	agents.buyer = []domain.Move{{Action: domain.ActAccept, Price: 6000, Message: okMsg}}
	if err := uc.Turn(ctx, 9); err != nil {
		t.Fatal(err)
	}
	last := negs.out[len(negs.out)-1]
	if last.Status != domain.NegAgreed || *last.Agreed != 6000 || negs.n.Round != 1 {
		t.Errorf("outcome = %+v round=%d", last, negs.n.Round)
	}

	other := domain.User{ID: 77}
	if _, err := uc.View(ctx, other, 9); kindOf(err) != domain.KindNotFound {
		t.Errorf("non-participant: %v", err)
	}
}

func msgOf(side domain.Side, a domain.MoveAction, price uint32) domain.NegotiationMessage {
	return domain.NegotiationMessage{Side: side, Move: domain.Move{Action: a, Price: price, Message: okMsg}}
}

func TestRedo(t *testing.T) {
	uc, negs := setupNeg(&scriptAgents{buyer: []domain.Move{{Action: domain.ActCounter, Price: 5200, Message: okMsg}}})
	ctx := context.Background()
	buyer := domain.User{ID: 100}
	negs.n.Status = domain.NegAgreed
	negs.n.Messages = []domain.NegotiationMessage{msgOf(domain.SideBuyer, domain.ActOffer, 5000), msgOf(domain.SideSeller, domain.ActCounter, 6000), msgOf(domain.SideBuyer, domain.ActAccept, 6000)}
	over := uint32(8000)
	if err := uc.Redo(ctx, buyer, 9, domain.Instruction{TargetPrice: &over}); kindOf(err) != domain.KindBadRequest {
		t.Errorf("over max: %v", err)
	}
	target := uint32(5300)
	if err := uc.Redo(ctx, buyer, 9, domain.Instruction{TargetPrice: &target, Note: "  付属品が未確認なので安くしたい  "}); err != nil {
		t.Fatal(err)
	}
	if negs.n.Status != domain.NegRunning || negs.n.MaxRounds != 6 || negs.instr.Note != "付属品が未確認なので安くしたい" {
		t.Errorf("after redo = %+v %+v", negs.n, negs.instr)
	}
	if err := uc.Turn(ctx, 9); err != nil {
		t.Fatal(err)
	}
	agents := uc.agents.(*scriptAgents)
	if got := agents.seen[len(agents.seen)-1].Instruction; got == nil || *got.TargetPrice != 5300 {
		t.Errorf("instruction not passed: %+v", got)
	}
	negs.n.Status = domain.NegAgreed
	if err := uc.Redo(ctx, buyer, 9, domain.Instruction{}); kindOf(err) != domain.KindConflict {
		t.Errorf("second redo: %v", err)
	}
}

// 「これ以上なら売る」が空欄のまま始まっていた交渉は、下限を守れないので続けない。
func TestTurn_BlankMinPriceFails(t *testing.T) {
	uc, negs := setupNeg(&scriptAgents{buyer: []domain.Move{{Action: domain.ActOffer, Price: 4500, Message: okMsg}}})
	items := uc.items.(*memItems)
	row := items.rows[1]
	row.MinPrice = nil
	items.rows[1] = row
	if err := uc.Turn(context.Background(), 9); err != nil || negs.failed == "" || len(negs.recorded) != 0 {
		t.Errorf("blank min price: %v %q %+v", err, negs.failed, negs.recorded)
	}
}

// setupReview は、交渉 9（購入者 100・出品者 200）がまとまった状態と、確認に使う依存を用意する。
func setupReview(agents *scriptAgents, buyerDemo, sellerDemo bool) (*NegotiationUsecase, *memNegs, *memReviews) {
	uc, negs := setupNeg(agents)
	users := newFakeUsers()
	users.byUID["b"] = domain.User{ID: 100, FirebaseUID: "b", IsDemo: buyerDemo}
	users.byUID["s"] = domain.User{ID: 200, FirebaseUID: "s", IsDemo: sellerDemo}
	reviews := &memReviews{order: domain.Order{ID: 12, BuyerID: 100, SellerID: 200}}
	uc.WithReview(reviews, users, true)
	return uc, negs, reviews
}

func agree(negs *memNegs, price uint32) {
	negs.n.Status, negs.n.AgreedPrice = domain.NegAgreed, &price
}

// 承認（＝購入）・見送り・交渉し直しは購入者だけ。出品者は 403 buyer_only。
func TestApprove_BuyerOnly(t *testing.T) {
	uc, negs, reviews := setupReview(&scriptAgents{}, false, false)
	agree(negs, 6000)
	ctx := context.Background()
	seller, buyer := domain.User{ID: 200}, domain.User{ID: 100}
	if _, err := uc.Approve(ctx, seller, 9, 6000); codeOf(err) != "buyer_only" || kindOf(err) != domain.KindForbidden {
		t.Errorf("seller approve: %v", err)
	}
	if err := uc.Decline(ctx, seller, 9); codeOf(err) != "buyer_only" {
		t.Errorf("seller decline: %v", err)
	}
	if err := uc.Redo(ctx, seller, 9, domain.Instruction{}); codeOf(err) != "buyer_only" {
		t.Errorf("seller redo: %v", err)
	}
	if len(reviews.approved) != 0 || reviews.declined != 0 || negs.redoUsed {
		t.Fatalf("seller must not change anything: %+v", reviews)
	}
	// 購入者は、見ていた金額を付けて承認する。ふつうの利用者には住所・支払い方法を求める
	id, err := uc.Approve(ctx, buyer, 9, 6000)
	if err != nil || id != 12 || len(reviews.approved) != 1 || reviews.approved[0] != 6000 || !reviews.profile[0] {
		t.Fatalf("buyer approve = %d %v %+v", id, err, reviews)
	}
	if len(reviews.shipped) != 0 {
		t.Error("a real seller ships by themselves")
	}
	if uc.RedoAvailable(ctx, NegotiationView{Negotiation: negs.n, Role: domain.SideSeller}) {
		t.Error("seller cannot redo")
	}
}

// 購入できない理由は、理由ごとの code で返す（すべて「売り切れ」にしない）。
func TestApprove_ErrorCodes(t *testing.T) {
	for want, cause := range map[string]error{
		"not_agreed":       domain.ErrNotAgreed,
		"price_changed":    domain.ErrPriceChanged,
		"address_required": domain.ErrAddressRequired,
		"payment_required": domain.ErrPaymentRequired,
		"already_sold":     domain.ErrAlreadySold,
		"item_unavailable": domain.ErrItemUnavailable,
	} {
		uc, negs, reviews := setupReview(&scriptAgents{}, false, false)
		agree(negs, 6000)
		reviews.err = cause
		_, err := uc.Approve(context.Background(), domain.User{ID: 100}, 9, 6000)
		if codeOf(err) != want || kindOf(err) != domain.KindConflict {
			t.Errorf("%s: got %v", want, err)
		}
	}
}

// 相手役の買い手は、まとまった金額ですぐに購入する（住所・支払い方法は求めない）。出品者も相手役ならすぐ発送する。
func TestTurn_DemoBuyerPurchasesAutomatically(t *testing.T) {
	accept := func() *scriptAgents {
		return &scriptAgents{buyer: []domain.Move{{Action: domain.ActAccept, Price: 6000, Message: okMsg}}}
	}
	history := []domain.NegotiationMessage{msgOf(domain.SideBuyer, domain.ActOffer, 5000), msgOf(domain.SideSeller, domain.ActCounter, 6000)}

	uc, negs, reviews := setupReview(accept(), true, true)
	negs.n.Messages, negs.n.Round = history, 1
	if err := uc.Turn(context.Background(), 9); err != nil {
		t.Fatal(err)
	}
	if len(reviews.approved) != 1 || reviews.approved[0] != 6000 || reviews.profile[0] || len(reviews.shipped) != 1 {
		t.Errorf("demo buyer = %+v", reviews)
	}

	// 買い手がふつうの利用者なら、自動では購入しない（出品者が相手役でも、何もしない）
	uc, negs, reviews = setupReview(accept(), false, true)
	negs.n.Messages, negs.n.Round = history, 1
	if err := uc.Turn(context.Background(), 9); err != nil {
		t.Fatal(err)
	}
	if len(reviews.approved) != 0 || len(reviews.shipped) != 0 {
		t.Errorf("real buyer must approve by themselves: %+v", reviews)
	}
	// その買い手が購入すると、相手役の出品者はすぐ発送する
	if _, err := uc.Approve(context.Background(), domain.User{ID: 100}, 9, 6000); err != nil || len(reviews.shipped) != 1 {
		t.Errorf("demo seller ships = %v %+v", err, reviews)
	}
}

// 期限切れの job が少し早く動いても、期限切れにならないままにしない: まだ期限でなければ、期限まで待って積み直す。
func TestExpire_TooEarlyIsRequeued(t *testing.T) {
	uc, _, reviews := setupReview(&scriptAgents{}, false, false)
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	uc.now = func() time.Time { return now }
	at := now.Add(3 * time.Second) // job が3秒早く動いた
	reviews.expires = &at
	err := uc.Expire(context.Background(), 9)
	if !errors.Is(err, ErrNotYet) || len(reviews.expired) != 0 {
		t.Fatalf("early expire = %v %+v", err, reviews.expired)
	}
	if w := NotYetWait(err); w < 3*time.Second || w > 5*time.Second {
		t.Errorf("wait = %v", w)
	}
	// 期限になったら終わらせる
	now = at
	if err := uc.Expire(context.Background(), 9); err != nil || len(reviews.expired) != 1 {
		t.Fatalf("expire at the deadline = %v %+v", err, reviews.expired)
	}
	// もう確認待ちでなければ（購入・見送り）何もしない。積み直しもしない
	if err := uc.Expire(context.Background(), 9); err != nil || len(reviews.expired) != 1 {
		t.Errorf("expire after the end = %v", err)
	}
}

// job が失われても、tick の見回りが期限を過ぎた交渉を拾う。
func TestExpireOverdue(t *testing.T) {
	uc, _, reviews := setupReview(&scriptAgents{}, false, false)
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	uc.now = func() time.Time { return now }
	at := now.Add(time.Minute)
	reviews.expires = &at
	if n, err := uc.ExpireOverdue(context.Background()); err != nil || n != 0 {
		t.Fatalf("before the deadline = %d %v", n, err)
	}
	now = now.Add(2 * time.Minute)
	if n, err := uc.ExpireOverdue(context.Background()); err != nil || n != 1 || len(reviews.expired) != 1 {
		t.Fatalf("after the deadline = %d %v", n, err)
	}
}

// 設定の誤り（4xx）は仕事の失敗にし、交渉は閉じない（直してから仕事を積み直せば続けられる）。
func TestTurn_AIConfigErrorFailsTheJobNotTheNegotiation(t *testing.T) {
	uc, negs := setupNeg(&scriptAgents{errs: 5, config: true})
	err := uc.Turn(context.Background(), 9)
	if !errors.Is(err, domain.ErrAIConfig) {
		t.Fatalf("err = %v", err)
	}
	if negs.failed != "" || negs.n.Status != domain.NegRunning || len(negs.recorded) != 0 {
		t.Errorf("a config error must not close the negotiation: %q %s", negs.failed, negs.n.Status)
	}
}

// 購入が確定したときに発送の期限（7日）を、発送したときに自動完了の日時（9日）を決める。期限は設定で変えられる。
func TestTradeTerms_Deadlines(t *testing.T) {
	uc, negs, reviews := setupReview(&scriptAgents{}, false, false)
	agree(negs, 6000)
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	uc.now = func() time.Time { return now }
	ctx := context.Background()
	if _, err := uc.Approve(ctx, domain.User{ID: 100}, 9, 6000); err != nil {
		t.Fatal(err)
	}
	if want := now.Add(7 * 24 * time.Hour); !reviews.shipDeadline.Equal(want) {
		t.Errorf("ship deadline = %v, want %v", reviews.shipDeadline, want)
	}
	if err := uc.Ship(ctx, domain.User{ID: 200}, 12); err != nil {
		t.Fatal(err)
	}
	if want := now.Add(9 * 24 * time.Hour); !reviews.autoCompleteAt.Equal(want) {
		t.Errorf("auto complete = %v, want %v", reviews.autoCompleteAt, want)
	}
	// デモ用に短くできる
	uc.WithTerms(domain.TradeTerms{ShipWithin: 10 * time.Minute, AutoCompleteAfter: 20 * time.Minute})
	agree(negs, 6000)
	_, _ = uc.Approve(ctx, domain.User{ID: 100}, 9, 6000)
	_ = uc.Ship(ctx, domain.User{ID: 200}, 12)
	if !reviews.shipDeadline.Equal(now.Add(10*time.Minute)) || !reviews.autoCompleteAt.Equal(now.Add(20*time.Minute)) {
		t.Errorf("overridden terms = %v %v", reviews.shipDeadline, reviews.autoCompleteAt)
	}
}
