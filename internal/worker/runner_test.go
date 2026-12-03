package worker

import (
	"context"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// memQueue は、種類ごとに積まれた job を古い順に返す。
type memQueue struct {
	pending []domain.Job
	done    []domain.JobType
}

func (q *memQueue) Claim(_ context.Context, types []domain.JobType, _ time.Duration) (domain.Job, bool, error) {
	for i, j := range q.pending {
		for _, t := range types {
			if j.Type == t {
				q.pending = append(q.pending[:i], q.pending[i+1:]...)
				return j, true, nil
			}
		}
	}
	return domain.Job{}, false, nil
}
func (q *memQueue) Done(context.Context, uint64) error                         { return nil }
func (q *memQueue) Retry(context.Context, uint64, time.Duration, string) error { return nil }
func (q *memQueue) Postpone(context.Context, uint64, time.Duration) error      { return nil }
func (q *memQueue) Fail(context.Context, uint64, string) error                 { return nil }
func (q *memQueue) Enqueue(context.Context, domain.JobType, uint64, time.Duration) error {
	return nil
}

func TestRunner_LowPriorityLast(t *testing.T) {
	q := &memQueue{pending: []domain.Job{
		{ID: 1, Type: domain.JobResearchSeed}, {ID: 2, Type: domain.JobResearchSeed},
		{ID: 3, Type: domain.JobMatchIntent}, {ID: 4, Type: domain.JobResearchItem},
	}}
	r := NewRunner(q, 3)
	var order []uint64
	for _, typ := range []domain.JobType{domain.JobResearchSeed, domain.JobMatchIntent, domain.JobResearchItem} {
		r.Handle(typ, func(_ context.Context, id uint64) error { order = append(order, id); return nil })
	}
	// RefID に ID を入れておく
	for i := range q.pending {
		q.pending[i].RefID = q.pending[i].ID
	}
	if n, err := r.RunFor(context.Background(), time.Second); err != nil || n != 4 {
		t.Fatalf("ran %d %v", n, err)
	}
	// 来場者の job（3, 4）が先、相手役の下調べ（1, 2）は後
	if len(order) != 4 || order[2] != 1 || order[3] != 2 || (order[0] != 3 && order[0] != 4) {
		t.Errorf("order = %v", order)
	}
}
