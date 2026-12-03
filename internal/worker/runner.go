// Package worker は、jobs を取り出して実行する。Cloud Scheduler の /internal/tick と、画面の定期更新から呼ばれる。
package worker

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

// Handler は job 1つを実行する。
type Handler func(ctx context.Context, refID uint64) error

// Runner は jobs を順に実行する。
type Runner struct {
	jobs        domain.JobRepository
	handlers    map[domain.JobType]Handler
	maxAttempts int
	lease       time.Duration
}

// NewRunner を作る。
func NewRunner(jobs domain.JobRepository, maxAttempts int) *Runner {
	return &Runner{jobs: jobs, handlers: map[domain.JobType]Handler{}, maxAttempts: maxAttempts, lease: 2 * time.Minute}
}

// Handle は、job の種類ごとの処理を登録する。登録していない種類の job は取り出さない。
func (r *Runner) Handle(t domain.JobType, h Handler) { r.handlers[t] = h }

// lowPriority は、ほかの job がないときだけ進める種類。
var lowPriority = map[domain.JobType]bool{domain.JobResearchSeed: true}

// types は、登録してある種類のうち、low が true なら後回しの種類、false ならそれ以外。
func (r *Runner) types(low bool) []domain.JobType {
	out := make([]domain.JobType, 0, len(r.handlers))
	for t := range r.handlers {
		if lowPriority[t] == low {
			out = append(out, t)
		}
	}
	return out
}

// claim は、ふつうの job を先に、なければ後回しの job を取り出す。
func (r *Runner) claim(ctx context.Context) (domain.Job, bool, error) {
	job, ok, err := r.jobs.Claim(ctx, r.types(false), r.lease)
	if err != nil || ok {
		return job, ok, err
	}
	if low := r.types(true); len(low) > 0 {
		return r.jobs.Claim(ctx, low, r.lease)
	}
	return domain.Job{}, false, nil
}

// RunFor は、budget の間、実行できる job を順に実行する。実行した数を返す。
func (r *Runner) RunFor(ctx context.Context, budget time.Duration) (int, error) {
	deadline := time.Now().Add(budget)
	n := 0
	for time.Now().Before(deadline) {
		job, ok, err := r.claim(ctx)
		if err != nil {
			return n, err
		}
		if !ok {
			return n, nil
		}
		n++
		r.run(ctx, job)
	}
	return n, nil
}

// AIBusyWait は、AI が混んでいたときに job をやり直すまでの待ち時間。
const AIBusyWait = 15 * time.Second

func (r *Runner) run(ctx context.Context, job domain.Job) {
	start := time.Now()
	err := r.handlers[job.Type](ctx, job.RefID)
	log := slog.With("job_id", job.ID, "type", job.Type, "ref_id", job.RefID, "ms", time.Since(start).Milliseconds())
	switch {
	case err == nil:
		if e := r.jobs.Done(ctx, job.ID); e != nil {
			log.ErrorContext(ctx, "job done update failed", "error", e)
		}
	case errors.Is(err, usecase.ErrBusy):
		// 上限で待たされただけなので、回数に数えずにあとでやり直す
		_ = r.jobs.Postpone(ctx, job.ID, usecase.RetryLater)
	case errors.Is(err, domain.ErrAIBusy):
		// AI が混んでいるだけなので、回数に数えずに少し待ってやり直す
		log.WarnContext(ctx, "ai busy, will retry soon")
		_ = r.jobs.Postpone(ctx, job.ID, AIBusyWait)
	case job.Attempts+1 < r.maxAttempts:
		log.WarnContext(ctx, "job failed, will retry", "error", err)
		_ = r.jobs.Retry(ctx, job.ID, time.Duration(job.Attempts+1)*30*time.Second, err.Error())
	default:
		log.ErrorContext(ctx, "job failed", "error", err)
		_ = r.jobs.Fail(ctx, job.ID, err.Error())
	}
}
