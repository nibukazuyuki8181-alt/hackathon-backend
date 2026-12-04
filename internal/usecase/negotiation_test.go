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
	redoUsed map[domain.Side]bool
	instr    *domain.Instruction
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
func (m *memNegs) Redo(_ context.Context, _ uint64, side domain.Side, in domain.Instruction) error {
	if m.n.Status != domain.NegAgreed || m.redoUsed[side] {
		return domain.ErrConflict
	}
	m.redoUsed[side] = true
	m.instr = &in
	m.n.Status, m.n.NextTurn, m.n.MaxRounds = domain.NegRunning, side, m.n.MaxRounds+domain.RedoExtraRounds
	return nil
}
func (m *memNegs) LatestInstruction(context.Context, uint64, domain.Side) (*domain.Instruction, error) {
	return m.instr, nil
}
func (m *memNegs) RedoUsed(context.Context, uint64) (bool, bool, error) {
	return m.redoUsed[domain.SideBuyer], m.redoUsed[domain.SideSeller], nil
}

type scriptAgents struct {
	buyer, seller []domain.Move
	errs          int
	busy          bool // errs の失敗を「AI が混んでいる」にする
	seen          []domain.BuyerView
}

func (s *scriptAgents) BuyerMove(_ context.Context, v domain.BuyerView) (domain.Move, string, error) {
	s.seen = append(s.seen, v)
	if s.errs > 0 {
		s.errs--
		if s.busy {
			return domain.Move{}, "", domain.ErrAIBusy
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
	negs := &memNegs{n: domain.Negotiation{ID: 9, ItemID: 1, IntentID: 2, BuyerID: 100, SellerID: 200, Status: domain.NegRunning, MaxRounds: 4, NextTurn: domain.SideBuyer},
		redoUsed: map[domain.Side]bool{}}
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
