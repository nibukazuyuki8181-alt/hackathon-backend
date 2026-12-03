package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

type memKnowledge struct {
	saved  map[uint64]string
	cached map[string]string
}

func (m *memKnowledge) SetKnowledge(_ context.Context, id uint64, text string) error {
	m.saved[id] = text
	return nil
}
func (m *memKnowledge) CachedKnowledge(_ context.Context, _ uint32, name string, _ time.Time) (string, bool, error) {
	t, ok := m.cached[name]
	return t, ok, nil
}

type memJobs struct{ enqueued []domain.JobType }

func (m *memJobs) Claim(context.Context, []domain.JobType, time.Duration) (domain.Job, bool, error) {
	return domain.Job{}, false, nil
}
func (m *memJobs) Done(context.Context, uint64) error                         { return nil }
func (m *memJobs) Retry(context.Context, uint64, time.Duration, string) error { return nil }
func (m *memJobs) Postpone(context.Context, uint64, time.Duration) error      { return nil }
func (m *memJobs) Fail(context.Context, uint64, string) error                 { return nil }
func (m *memJobs) Enqueue(_ context.Context, t domain.JobType, _ uint64, _ time.Duration) error {
	m.enqueued = append(m.enqueued, t)
	return nil
}

type fakeResearcher struct {
	text  string
	err   error
	calls int
}

func (f *fakeResearcher) ResearchItem(context.Context, domain.ResearchInput) (string, error) {
	f.calls++
	return f.text, f.err
}

func setupResearch(name string, ai *fakeResearcher, cached map[string]string) (*ResearchUsecase, *memKnowledge, *memJobs) {
	items := &memItems{rows: map[uint64]domain.ItemDetail{1: {Item: domain.Item{ID: 1, CategoryID: 1, Name: name, Status: domain.ItemActive}}}}
	k := &memKnowledge{saved: map[uint64]string{}, cached: cached}
	j := &memJobs{}
	return NewResearchUsecase(items, k, memCategories{}, j, ai, time.Now), k, j
}

func TestResearch(t *testing.T) {
	ctx := context.Background()

	// 調べられたら保存して、マッチングへ
	ai := &fakeResearcher{text: "  ・ジャンル: 青春小説\n・読後感: 前向きに終わる  "}
	uc, k, j := setupResearch("かがみの孤城", ai, map[string]string{})
	if err := uc.Research(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if k.saved[1] != "・ジャンル: 青春小説\n・読後感: 前向きに終わる" || len(j.enqueued) != 1 || j.enqueued[0] != domain.JobMatchItem {
		t.Errorf("saved=%q jobs=%v", k.saved[1], j.enqueued)
	}

	// 特定できない（UNKNOWN）は空として保存
	uc, k, _ = setupResearch("黒のリュック", &fakeResearcher{text: "UNKNOWN"}, map[string]string{})
	_ = uc.Research(ctx, 1)
	if v, ok := k.saved[1]; !ok || v != "" {
		t.Errorf("unknown saved = %q %v", v, ok)
	}

	// 同じ名前を前に調べていれば、AI を呼ばない
	ai = &fakeResearcher{text: "x"}
	uc, k, _ = setupResearch("コンビニ人間", ai, map[string]string{"コンビニ人間": "・前に調べた"})
	_ = uc.Research(ctx, 1)
	if ai.calls != 0 || k.saved[1] != "・前に調べた" {
		t.Errorf("cache: calls=%d saved=%q", ai.calls, k.saved[1])
	}

	// AI が混んでいたら、マッチングに進まずにやり直す
	uc, _, j = setupResearch("x", &fakeResearcher{err: domain.ErrAIBusy}, map[string]string{})
	if err := uc.Research(ctx, 1); !errors.Is(err, domain.ErrAIBusy) || len(j.enqueued) != 0 {
		t.Errorf("busy: %v %v", err, j.enqueued)
	}

	// ほかの失敗では、下調べなしでマッチングに進む
	uc, _, j = setupResearch("x", &fakeResearcher{err: errors.New("bad request")}, map[string]string{})
	if err := uc.Research(ctx, 1); err != nil || len(j.enqueued) != 1 {
		t.Errorf("error: %v %v", err, j.enqueued)
	}

	// 下調べを止めている（AI が nil）ときも、マッチングに進む
	uc2 := NewResearchUsecase(&memItems{rows: map[uint64]domain.ItemDetail{1: {Item: domain.Item{ID: 1, Status: domain.ItemActive}}}},
		&memKnowledge{saved: map[uint64]string{}}, memCategories{}, j, nil, time.Now)
	j.enqueued = nil
	if err := uc2.Research(ctx, 1); err != nil || len(j.enqueued) != 1 {
		t.Errorf("disabled: %v %v", err, j.enqueued)
	}
}
