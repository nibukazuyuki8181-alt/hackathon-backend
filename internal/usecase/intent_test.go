package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

type memIntents struct {
	rows    map[uint64]domain.Intent
	rematch int
}

func (m *memIntents) Create(_ context.Context, in domain.Intent) (domain.Intent, error) {
	in.ID = uint64(len(m.rows) + 1)
	m.rows[in.ID] = in
	return in, nil
}
func (m *memIntents) Find(_ context.Context, id uint64) (domain.Intent, error) {
	in, ok := m.rows[id]
	if !ok {
		return in, domain.ErrNotFound
	}
	return in, nil
}
func (m *memIntents) ListByUser(context.Context, uint64) ([]domain.Intent, error) { return nil, nil }
func (m *memIntents) Update(_ context.Context, id uint64, ch domain.IntentChanges, rematch bool) error {
	in := m.rows[id]
	if ch.MaxPrice != nil {
		in.MaxPrice = *ch.MaxPrice
	}
	if ch.OriginalText != nil {
		in.OriginalText = *ch.OriginalText
	}
	if ch.Conditions != nil {
		in.Conditions = *ch.Conditions
	}
	if ch.Paused != nil {
		if *ch.Paused && in.Status == domain.IntentActive {
			in.Status = domain.IntentPaused
		} else if !*ch.Paused && in.Status == domain.IntentPaused {
			in.Status = domain.IntentActive
		}
	}
	m.rows[id] = in
	if rematch {
		m.rematch++
	}
	return nil
}
func (m *memIntents) Delete(_ context.Context, id uint64) error {
	in := m.rows[id]
	in.Status = domain.IntentDeleted
	m.rows[id] = in
	return nil
}
func (m *memIntents) CountCreatedSince(context.Context, uint64, time.Time) (int, error) {
	return len(m.rows), nil
}

func newIntentUC(ai *fakeAI) (*IntentUsecase, *memIntents) {
	repo := &memIntents{rows: map[uint64]domain.Intent{}}
	return NewIntentUsecase(repo, memCategories{}, ai, 0, time.Now), repo
}

func TestIntent_ParseAndCreate(t *testing.T) {
	ai := &fakeAI{}
	uc, repo := newIntentUC(ai)
	u := domain.User{ID: 1}
	p, err := uc.Parse(context.Background(), u, "Ankerの充電器、7000円以下")
	if err != nil || p.Conditions.CategoryID != 1 || p.BudgetHint == nil || *p.BudgetHint != 7000 {
		t.Fatalf("parse = %+v, %v", p, err)
	}
	if _, err := uc.Parse(context.Background(), u, " "); kindOf(err) != domain.KindBadRequest {
		t.Errorf("empty text: %v", err)
	}
	ai.err = errors.New("boom")
	if _, err := uc.Parse(context.Background(), u, "充電器"); kindOf(err) != domain.KindUnavailable {
		t.Errorf("ai failure: %v", err)
	}

	in := CreateIntentInput{Text: "充電器", Conditions: p.Conditions, MaxPrice: 7000}
	got, err := uc.Create(context.Background(), u, in)
	if err != nil || got.Status != domain.IntentActive || got.NegotiationStyle != domain.StyleBalanced || got.MaxPrice != 7000 {
		t.Fatalf("create = %+v, %v", got, err)
	}
	bad := in
	bad.MaxPrice = 100
	if _, err := uc.Create(context.Background(), u, bad); kindOf(err) != domain.KindBadRequest {
		t.Errorf("cheap: %v", err)
	}
	if _, err := uc.Get(context.Background(), domain.User{ID: 2}, got.ID); kindOf(err) != domain.KindNotFound {
		t.Errorf("other user: %v", err)
	}

	paused := true
	if it, err := uc.Update(context.Background(), u, got.ID, UpdateIntentInput{Paused: &paused}); err != nil || it.Status != domain.IntentPaused {
		t.Errorf("pause = %+v, %v", it.Status, err)
	}
	resume := false
	if _, err := uc.Update(context.Background(), u, got.ID, UpdateIntentInput{Paused: &resume}); err != nil || repo.rematch != 1 {
		t.Errorf("resume should rematch: %v, %d", err, repo.rematch)
	}

	// 募集中なら、文章と条件を変えられ、もう一度探す
	text := "  ノートPCも充電できる充電器  "
	cond := domain.IntentConditions{CategoryID: 1, DesiredCondition: domain.ConditionGood,
		Required: []domain.Criterion{{Key: "brand", Op: domain.OpEq, Value: "Anker"}, {Key: "unknown_key", Op: domain.OpEq, Value: "x"}}}
	it, err := uc.Update(context.Background(), u, got.ID, UpdateIntentInput{Text: &text, Conditions: &cond})
	if err != nil || it.OriginalText != "ノートPCも充電できる充電器" || len(it.Conditions.Required) != 1 || repo.rematch != 2 {
		t.Errorf("edit = %+v, %v, rematch=%d", it, err, repo.rematch)
	}
	empty := " "
	if _, err := uc.Update(context.Background(), u, got.ID, UpdateIntentInput{Text: &empty}); kindOf(err) != domain.KindBadRequest {
		t.Errorf("empty text: %v", err)
	}

	row := repo.rows[got.ID]
	row.Status = domain.IntentNegotiating
	repo.rows[got.ID] = row
	price := int64(8000)
	if _, err := uc.Update(context.Background(), u, got.ID, UpdateIntentInput{MaxPrice: &price}); kindOf(err) != domain.KindConflict {
		t.Errorf("negotiating price: %v", err)
	}
}
