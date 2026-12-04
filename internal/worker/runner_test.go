package worker

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

// memQueue は、種類ごとに積まれた job を古い順に返す。
type memQueue struct {
	pending []domain.Job
	settled []settled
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
func (q *memQueue) Done(ctx context.Context, id uint64) error {
	q.note("done", id, 0, ctx)
	return nil
}
func (q *memQueue) Retry(ctx context.Context, id uint64, after time.Duration, _ string) error {
	q.note("retry", id, after, ctx)
	return nil
}
func (q *memQueue) Postpone(ctx context.Context, id uint64, after time.Duration) error {
	q.note("postpone", id, after, ctx)
	return nil
}
func (q *memQueue) Fail(ctx context.Context, id uint64, _ string) error {
	q.note("fail", id, 0, ctx)
	return nil
}
func (q *memQueue) Enqueue(context.Context, domain.JobType, uint64, time.Duration) error {
	return nil
}

// settled は、job の結果の記録1回（どの後始末が、どの context で呼ばれたか）。
type settled struct {
	what   string
	id     uint64
	after  time.Duration
	ctxErr error // 後始末に渡された context が、もう取り消されていたか
}

func (q *memQueue) note(what string, id uint64, after time.Duration, ctx context.Context) {
	q.settled = append(q.settled, settled{what, id, after, ctx.Err()})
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

// 画面の定期更新（/jobs/run）で通信が切れても、取り出した job は最後まで処理して結果を記録する
// （記録できないと、job が「処理中」のまま貸し出し切れまで止まる）。通信が切れたあとは、新しい job を取り出さない。
func TestRunner_ClientDisconnectDoesNotStrandTheJob(t *testing.T) {
	q := &memQueue{pending: []domain.Job{{ID: 1, Type: domain.JobNegotiateTurn}, {ID: 2, Type: domain.JobNegotiateTurn}}}
	r := NewRunner(q, 3)
	ctx, disconnect := context.WithCancel(context.Background())
	var handlerCtxErr error
	ran := 0
	r.Handle(domain.JobNegotiateTurn, func(jobCtx context.Context, _ uint64) error {
		ran++
		disconnect() // 処理の途中で、呼び出し元の通信が切れる
		handlerCtxErr = jobCtx.Err()
		if _, ok := jobCtx.Deadline(); !ok {
			t.Error("each job must have its own time limit")
		}
		return nil
	})
	n, err := r.RunFor(ctx, time.Minute)
	if err != nil || n != 1 || ran != 1 {
		t.Fatalf("ran %d jobs (handler %d) %v", n, ran, err)
	}
	if handlerCtxErr != nil {
		t.Errorf("the job must not be cancelled by the caller: %v", handlerCtxErr)
	}
	if len(q.settled) != 1 || q.settled[0].what != "done" || q.settled[0].ctxErr != nil {
		t.Errorf("the result must be recorded with a live context: %+v", q.settled)
	}
	if len(q.pending) != 1 {
		t.Errorf("after the disconnect, no more jobs should be claimed: %d left", len(q.pending))
	}
}

// job ごとの制限時間を過ぎたら処理を打ち切り、結果（やり直し）は別の context で記録する。
func TestRunner_JobTimeoutIsSettled(t *testing.T) {
	q := &memQueue{pending: []domain.Job{{ID: 1, Type: domain.JobMatchItem}}}
	r := NewRunner(q, 3).WithJobTimeout(20 * time.Millisecond)
	if r.lease <= r.jobTimeout {
		t.Fatalf("lease (%v) must be longer than the job timeout (%v)", r.lease, r.jobTimeout)
	}
	r.Handle(domain.JobMatchItem, func(ctx context.Context, _ uint64) error {
		<-ctx.Done() // 終わらない処理
		return ctx.Err()
	})
	if n, err := r.RunFor(context.Background(), time.Second); err != nil || n != 1 {
		t.Fatalf("ran %d %v", n, err)
	}
	if len(q.settled) != 1 || q.settled[0].what != "retry" || q.settled[0].ctxErr != nil {
		t.Errorf("settled = %+v", q.settled)
	}
}

func TestRunner_Outcomes(t *testing.T) {
	cases := []struct {
		name     string
		job      domain.Job
		err      error
		what     string
		min, max time.Duration
	}{
		{"成功", domain.Job{ID: 1}, nil, "done", 0, 0},
		{"AI の混雑は回数に数えず、ばらつきを付けて待つ", domain.Job{ID: 1}, domain.ErrAIBusy, "postpone", AIBusyWait, AIBusyWait * 3 / 2},
		{"交渉の上限も回数に数えない", domain.Job{ID: 1}, usecase.ErrBusy, "postpone", usecase.RetryLater, usecase.RetryLater * 3 / 2},
		{"まだ早い job は、言われた時間だけ待って積み直す", domain.Job{ID: 1}, usecase.NotYetError{Wait: 3 * time.Second}, "postpone", 3 * time.Second, 5 * time.Second},
		{"失敗はやり直す", domain.Job{ID: 1}, errors.New("boom"), "retry", 30 * time.Second, 45 * time.Second},
		{"最後の失敗はあきらめる", domain.Job{ID: 1, Attempts: 2}, errors.New("boom"), "fail", 0, 0},
	}
	for _, c := range cases {
		q := &memQueue{pending: []domain.Job{{ID: c.job.ID, Type: domain.JobMatchItem, Attempts: c.job.Attempts}}}
		r := NewRunner(q, 3)
		r.Handle(domain.JobMatchItem, func(context.Context, uint64) error { return c.err })
		_, _ = r.RunFor(context.Background(), time.Second)
		if len(q.settled) != 1 || q.settled[0].what != c.what || q.settled[0].after < c.min || q.settled[0].after > c.max {
			t.Errorf("%s: settled = %+v", c.name, q.settled)
		}
	}
}

// 貸し出し切れで何度も取り直された job（処理の途中でインスタンスが止まる など）は、実行せずにあきらめる。
func TestRunner_AbandonsJobAfterRepeatedLeaseExpiry(t *testing.T) {
	q := &memQueue{pending: []domain.Job{{ID: 1, Type: domain.JobMatchItem, Attempts: 3}}}
	r := NewRunner(q, 3)
	ran := false
	r.Handle(domain.JobMatchItem, func(context.Context, uint64) error { ran = true; return nil })
	_, _ = r.RunFor(context.Background(), time.Second)
	if ran || len(q.settled) != 1 || q.settled[0].what != "fail" {
		t.Errorf("ran=%v settled=%+v", ran, q.settled)
	}
}
