package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

type memNegs struct {
	n        domain.Negotiation
	recorded []domain.Move
	out      []domain.Outcome
	failed   string
}

func (m *memNegs) Find(context.Context, uint64) (domain.Negotiation, error) { return m.n, nil }
func (m *memNegs) Record(_ context.Context, _ uint64, side domain.Side, mv domain.Move, _ string, out domain.Outcome, _ *time.Time) error {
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

type scriptAgents struct {
	buyer, seller []domain.Move
	errs          int
	seen          []domain.BuyerView
}

func (s *scriptAgents) BuyerMove(_ context.Context, v domain.BuyerView) (domain.Move, string, error) {
	s.seen = append(s.seen, v)
	if s.errs > 0 {
		s.errs--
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
	negs := &memNegs{n: domain.Negotiation{ID: 9, ItemID: 1, IntentID: 2, Status: domain.NegRunning, MaxRounds: 4, NextTurn: domain.SideBuyer}}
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
