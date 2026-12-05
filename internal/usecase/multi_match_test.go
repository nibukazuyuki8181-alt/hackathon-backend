package usecase

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// 複数の相手と同時に交渉する（12/5 決定）ときに、守ること。

// manyNegs は、同じ出品に対する複数の交渉（購入希望者ごとに1つ）。
type manyNegs struct {
	domain.NegotiationRepository
	rows   map[uint64]domain.Negotiation
	failed map[uint64]string
}

func (m *manyNegs) Find(_ context.Context, id uint64) (domain.Negotiation, error) {
	n, ok := m.rows[id]
	if !ok {
		return domain.Negotiation{}, domain.ErrNotFound
	}
	return n, nil
}
func (m *manyNegs) Record(_ context.Context, id uint64, side domain.Side, _ int, mv domain.Move, _ string, out domain.Outcome, _ *time.Time) error {
	n := m.rows[id]
	n.Messages = append(n.Messages, domain.NegotiationMessage{Side: side, Move: mv})
	n.Status, n.Round, n.NextTurn = out.Status, out.Round, out.NextTurn
	m.rows[id] = n
	return nil
}
func (m *manyNegs) Fail(_ context.Context, id uint64, reason string) error {
	if m.failed == nil {
		m.failed = map[uint64]string{}
	}
	m.failed[id] = reason
	n := m.rows[id]
	n.Status = domain.NegFailed
	m.rows[id] = n
	return nil
}
func (m *manyNegs) LatestInstruction(context.Context, uint64, domain.Side) (*domain.Instruction, error) {
	return nil, nil
}

// 商品の交渉係（出品者側の AI）に渡すのは、その交渉のやりとりだけ。同じ商品の、ほかの購入希望者との交渉の金額は渡さない。
// 探しものの交渉係にも、ほかの購入希望者のことは渡さない。
func TestTurn_SellerAgentSeesOnlyItsOwnNegotiation(t *testing.T) {
	min := uint32(5000)
	items := &memItems{rows: map[uint64]domain.ItemDetail{1: {Item: domain.Item{ID: 1, CategoryID: 1, Name: "充電器", MinPrice: &min,
		NegotiationStyle: domain.StyleBalanced, NegotiatingCount: 2, MatchedCount: 1}}}}
	intents := &memIntents{rows: map[uint64]domain.Intent{
		2: {ID: 2, MaxPrice: 7000, NegotiationStyle: domain.StyleBalanced},
		3: {ID: 3, MaxPrice: 9000, NegotiationStyle: domain.StyleBalanced},
		4: {ID: 4, MaxPrice: 9900, NegotiationStyle: domain.StyleBalanced},
	}}
	offer := func(price uint32) []domain.NegotiationMessage {
		return []domain.NegotiationMessage{{Side: domain.SideBuyer, Move: domain.Move{Action: domain.ActOffer, Price: price, Message: okMsg}}}
	}
	agreed := uint32(8800)
	negs := &manyNegs{rows: map[uint64]domain.Negotiation{
		// この交渉（購入者A）の番。購入者Aの提示は 5600
		9: {ID: 9, ItemID: 1, IntentID: 2, BuyerID: 100, SellerID: 200, Status: domain.NegRunning, MaxRounds: 4, NextTurn: domain.SideSeller, Messages: offer(5600)},
		// 同じ商品の、ほかの購入希望者との交渉（提示 8700・まとまった金額 8800）
		10: {ID: 10, ItemID: 1, IntentID: 3, BuyerID: 101, SellerID: 200, Status: domain.NegRunning, MaxRounds: 4, NextTurn: domain.SideSeller, Messages: offer(8700)},
		11: {ID: 11, ItemID: 1, IntentID: 4, BuyerID: 102, SellerID: 200, Status: domain.NegAgreed, MaxRounds: 4, AgreedPrice: &agreed, Messages: offer(8800)},
	}}
	agents := &viewAgents{}
	uc := NewNegotiationUsecase(negs, items, intents, memCategories{}, agents, 72*time.Hour, time.Now)
	if err := uc.Turn(context.Background(), 9); err != nil {
		t.Fatal(err)
	}
	if len(agents.seller) != 1 {
		t.Fatalf("seller agent calls = %d", len(agents.seller))
	}
	v := agents.seller[0]
	if len(v.History) != 1 || v.History[0].Move.Price != 5600 || v.MinPrice != 5000 {
		t.Errorf("seller view = %+v", v)
	}
	for _, m := range v.History {
		if m.Move.Price == 8700 || m.Move.Price == 8800 {
			t.Errorf("the seller agent was given another buyer's price: %+v", m)
		}
	}
	// 次は購入者Aの番。探しものの交渉係にも、この交渉のやりとりだけが渡る
	if err := uc.Turn(context.Background(), 9); err != nil {
		t.Fatal(err)
	}
	b := agents.buyer[0]
	if len(b.History) != 2 || b.MaxPrice != 7000 {
		t.Errorf("buyer view = %+v", b)
	}
	for _, m := range b.History {
		if m.Move.Price == 8700 || m.Move.Price == 8800 {
			t.Errorf("the buyer agent was given another buyer's price: %+v", m)
		}
	}
}

// 交渉の途中で、出品者が「これ以上なら売る」を上げた・購入者が「これ以下なら買う」を下げたら、前に出した提示は有効でなくなる。
// その提示を受け入れても、まとめない（交渉を終わらせる）。
func TestTurn_StaleAcceptEndsTheNegotiation(t *testing.T) {
	// 出品者の前の提示は 6000。そのあと出品者が「これ以上なら売る」を 6500 に上げた
	agents := &scriptAgents{buyer: []domain.Move{{Action: domain.ActAccept, Price: 6000, Message: okMsg}}}
	uc, negs := setupNeg(agents)
	negs.n.Round = 1
	negs.n.Messages = []domain.NegotiationMessage{
		{Side: domain.SideBuyer, Move: domain.Move{Action: domain.ActOffer, Price: 5500, Message: okMsg}},
		{Side: domain.SideSeller, Move: domain.Move{Action: domain.ActCounter, Price: 6000, Message: okMsg}},
	}
	items := uc.items.(*memItems)
	d := items.rows[1]
	raised := uint32(6500)
	d.MinPrice = &raised
	items.rows[1] = d
	if err := uc.Turn(context.Background(), 9); err != nil {
		t.Fatal(err)
	}
	if negs.failed == "" || len(negs.recorded) != 0 || negs.n.Status != domain.NegFailed {
		t.Errorf("an accept below the seller's new floor must not be recorded: failed=%q recorded=%+v", negs.failed, negs.recorded)
	}
	// 理由の記録に、金額を入れない
	if strings.ContainsAny(negs.failed, "0123456789") {
		t.Errorf("the reason must not carry a price: %q", negs.failed)
	}
}

// 出品者には、まだ売れていない交渉の金額・発言・期限を渡さない（NegotiationUsecase.View / List）。売れた交渉は見える。
func TestNegotiationView_HidesPricesFromSellerUntilSold(t *testing.T) {
	min := uint32(5000)
	items := &memItems{rows: map[uint64]domain.ItemDetail{1: {Item: domain.Item{ID: 1, OwnerID: 200, CategoryID: 1, MinPrice: &min}}}}
	price := uint32(6000)
	exp := time.Now().Add(time.Hour)
	msgs := []domain.NegotiationMessage{{Side: domain.SideBuyer, Move: domain.Move{Action: domain.ActOffer, Price: 6000, Message: okMsg, Reason: "理由"}}}
	seller, buyer, stranger := domain.User{ID: 200}, domain.User{ID: 100}, domain.User{ID: 300}
	for _, st := range []domain.NegotiationStatus{domain.NegRunning, domain.NegAgreed, domain.NegFailed, domain.NegDeclined, domain.NegExpired, domain.NegCancelled, domain.NegCompleted} {
		n := domain.Negotiation{ID: 9, ItemID: 1, IntentID: 2, BuyerID: 100, SellerID: 200, Status: st, Round: 1, MaxRounds: 4, Messages: msgs}
		if st == domain.NegAgreed || st == domain.NegCompleted {
			n.AgreedPrice, n.ExpiresAt = &price, &exp
		}
		uc := NewNegotiationUsecase(&memNegs{n: n}, items, &memIntents{rows: map[uint64]domain.Intent{}}, memCategories{}, nil, 72*time.Hour, time.Now)
		v, err := uc.View(context.Background(), seller, 9)
		if err != nil {
			t.Fatal(err)
		}
		sold := st == domain.NegCompleted
		if v.Hidden == sold || (len(v.Negotiation.Messages) != 0) != sold || (v.Negotiation.AgreedPrice != nil) != sold || (!sold && v.Negotiation.ExpiresAt != nil) {
			t.Errorf("%s as the seller: hidden=%v messages=%d price=%v", st, v.Hidden, len(v.Negotiation.Messages), v.Negotiation.AgreedPrice)
		}
		// 購入者には、自分の交渉なので見える（理由だけは出さない）
		b, err := uc.View(context.Background(), buyer, 9)
		if err != nil || b.Hidden || len(b.Negotiation.Messages) != 1 || b.Negotiation.Messages[0].Move.Reason != "" {
			t.Errorf("%s as the buyer: %+v %v", st, b, err)
		}
		if _, err := uc.View(context.Background(), stranger, 9); kindOf(err) != domain.KindNotFound {
			t.Errorf("%s as a stranger: %v", st, err)
		}
	}
}

// 相手役（テスト用アカウント）の買い手は、金額がまとまったらすぐ購入する（来場者の出品は、最初に金額がまとまった相手役が買う）。
// 複数の相手役と同時に交渉していても、まとまった交渉ごとに購入を試みる（2人目からは、リポジトリが「売り切れ」で断る）。
func TestTurn_DemoBuyerPurchasesAsSoonAsAgreed(t *testing.T) {
	agents := &scriptAgents{buyer: []domain.Move{{Action: domain.ActAccept, Price: 6000, Message: okMsg}}}
	uc, negs := setupNeg(agents)
	negs.n.Round = 1
	negs.n.Messages = []domain.NegotiationMessage{
		{Side: domain.SideBuyer, Move: domain.Move{Action: domain.ActOffer, Price: 5500, Message: okMsg}},
		{Side: domain.SideSeller, Move: domain.Move{Action: domain.ActCounter, Price: 6000, Message: okMsg}},
	}
	reviews := &memReviews{}
	uc.WithReview(reviews, demoUsers{demo: map[uint64]bool{100: true}}, true)
	if err := uc.Turn(context.Background(), 9); err != nil {
		t.Fatal(err)
	}
	if len(reviews.approved) != 1 || reviews.approved[0] != 6000 || reviews.profile[0] {
		t.Errorf("the demo buyer must purchase at the agreed price without address/payment: %+v %+v", reviews.approved, reviews.profile)
	}
	// 先にほかの相手役が買っていたら（売り切れ）、何も起きない（エラーにしない）
	agents.buyer = []domain.Move{{Action: domain.ActAccept, Price: 6000, Message: okMsg}}
	negs.n.Status, negs.n.NextTurn = domain.NegRunning, domain.SideBuyer
	negs.n.Messages = negs.n.Messages[:2]
	reviews.err = domain.ErrAlreadySold
	if err := uc.Turn(context.Background(), 9); err != nil {
		t.Errorf("a sold-out auto purchase must not fail the job: %v", err)
	}
}

type demoUsers struct {
	domain.UserRepository
	demo map[uint64]bool
}

func (d demoUsers) FindByID(_ context.Context, id uint64) (domain.User, error) {
	return domain.User{ID: id, IsDemo: d.demo[id]}, nil
}
