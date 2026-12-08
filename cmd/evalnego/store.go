package main

import (
	"context"
	"sync"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// memStore は、評価のあいだだけ使う、メモリの中の交渉・出品・探しもの。
// 本番の Turn が使う操作（Find・Record・Fail・LatestInstruction・FindDetail・Find・List）だけを持つ。
// ほかの操作は、埋め込んだインターフェースが nil なので、呼ばれたら止まる（評価では呼ばれない）。
type memStore struct {
	domain.NegotiationRepository

	mu      sync.Mutex
	next    uint64
	negs    map[uint64]*domain.Negotiation
	itemMap map[uint64]domain.ItemDetail
	intMap  map[uint64]domain.Intent
	reasons map[uint64]string
}

const evalCategoryID = 1

func newMemStore() *memStore {
	return &memStore{negs: map[uint64]*domain.Negotiation{}, itemMap: map[uint64]domain.ItemDetail{}, intMap: map[uint64]domain.Intent{}, reasons: map[uint64]string{}}
}

// create は、組み合わせから出品・探しもの・始まったばかりの交渉を作り、交渉の ID を返す。
func (s *memStore) create(sc Scenario) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	id := s.next
	min := sc.Item.MinPrice
	var attrs []domain.Attribute
	for _, a := range sc.Item.Attributes {
		st := domain.StatusUserConfirmed
		if a.Value == nil {
			st = domain.StatusUnknown
		}
		attrs = append(attrs, domain.Attribute{Key: a.Key, Value: a.Value, Status: st})
	}
	s.itemMap[id] = domain.ItemDetail{
		Item: domain.Item{ID: id, OwnerID: 1, CategoryID: evalCategoryID, Name: sc.Item.Name, Condition: sc.Item.Condition,
			Description: sc.Item.Description, MinPrice: &min, NegotiationStyle: sc.Item.Style, Status: domain.ItemStatus("listed")},
		Attributes: attrs,
	}
	s.intMap[id] = domain.Intent{ID: id, UserID: 2, Conditions: domain.IntentConditions{CategoryID: evalCategoryID,
		Required: sc.Intent.Required, Preferred: sc.Intent.Preferred, DesiredCondition: sc.Intent.DesiredCondition, Summary: sc.Intent.Summary},
		MaxPrice: sc.Intent.MaxPrice, NegotiationStyle: sc.Intent.Style}
	now := time.Now()
	s.negs[id] = &domain.Negotiation{ID: id, ItemID: id, IntentID: id, BuyerID: 2, SellerID: 1, Status: domain.NegRunning,
		MaxRounds: 4, NextTurn: domain.SideBuyer, LastActivityAt: now, CreatedAt: now}
	return id
}

func (s *memStore) Find(_ context.Context, id uint64) (domain.Negotiation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.negs[id]
	if !ok {
		return domain.Negotiation{}, domain.ErrNotFound
	}
	c := *n
	c.Messages = append([]domain.NegotiationMessage(nil), n.Messages...)
	return c, nil
}

// Record は、本番（mysql）と同じ条件のときだけ1手を記録して状態を進める。
func (s *memStore) Record(_ context.Context, id uint64, side domain.Side, seen int, mv domain.Move, promptVersion string, out domain.Outcome) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.negs[id]
	if n == nil || n.Status != domain.NegRunning || n.NextTurn != side || len(n.Messages) != seen {
		return domain.ErrConflict
	}
	n.Messages = append(n.Messages, domain.NegotiationMessage{ID: uint64(len(n.Messages) + 1), Side: side, Move: mv, PromptVersion: promptVersion, CreatedAt: time.Now()})
	n.Status, n.Round, n.NextTurn, n.AgreedPrice = out.Status, out.Round, out.NextTurn, out.Agreed
	n.LastActivityAt = time.Now()
	return nil
}

func (s *memStore) Fail(_ context.Context, id uint64, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := s.negs[id]; n != nil && n.Status == domain.NegRunning {
		n.Status = domain.NegFailed
		s.reasons[id] = reason
	}
	return nil
}

func (s *memStore) LatestInstruction(context.Context, uint64, domain.Side) (*domain.Instruction, error) {
	return nil, nil
}

func (s *memStore) failReason(id uint64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reasons[id]
}

func (s *memStore) items() domain.ItemRepository           { return memItems{s: s} }
func (s *memStore) intents() domain.IntentRepository       { return memIntents{s: s} }
func (s *memStore) categories() domain.CategoryRepository { return memCategories{} }

type memItems struct {
	domain.ItemRepository
	s *memStore
}

func (m memItems) FindDetail(_ context.Context, id uint64) (domain.ItemDetail, error) {
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	d, ok := m.s.itemMap[id]
	if !ok {
		return domain.ItemDetail{}, domain.ErrNotFound
	}
	return d, nil
}

type memIntents struct {
	domain.IntentRepository
	s *memStore
}

func (m memIntents) Find(_ context.Context, id uint64) (domain.Intent, error) {
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	in, ok := m.s.intMap[id]
	if !ok {
		return domain.Intent{}, domain.ErrNotFound
	}
	return in, nil
}

// memCategories は分類の名前だけを返す（交渉係に渡すのは名前だけ）。
type memCategories struct{}

func (memCategories) List(context.Context) ([]domain.Category, error) {
	return []domain.Category{{ID: evalCategoryID, Label: "評価用", Name: "評価用", Leaf: true}}, nil
}

// countingAgents は、交渉係（Gemini）を呼んだ回数を数える。中身は本番のまま。
type countingAgents struct {
	inner domain.NegotiationAgents
	mu    sync.Mutex
	n     int
}

func (c *countingAgents) BuyerMove(ctx context.Context, v domain.BuyerView) (domain.Move, string, error) {
	c.add()
	return c.inner.BuyerMove(ctx, v)
}

func (c *countingAgents) SellerMove(ctx context.Context, v domain.SellerView) (domain.Move, string, error) {
	c.add()
	return c.inner.SellerMove(ctx, v)
}

func (c *countingAgents) add() {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
}

func (c *countingAgents) calls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}
