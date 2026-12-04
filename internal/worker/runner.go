// Package worker は、jobs を取り出して実行する。Cloud Scheduler の /internal/tick と、画面の定期更新から呼ばれる。
package worker

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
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
	jobTimeout  time.Duration // job 1つの処理の上限
	lease       time.Duration // job を自分のものにしておく時間。jobTimeout より長くする（処理中にほかが取り直さないように）
	jitter      func(d time.Duration) time.Duration
}

const (
	// DefaultJobTimeout は、job 1つの処理の上限の既定値（JOB_TIMEOUT）。
	DefaultJobTimeout = 90 * time.Second
	// leaseMargin は、処理の上限を過ぎてから後始末（結果の記録）が終わるまでの余裕。
	leaseMargin = 30 * time.Second
	// cleanupTimeout は、後始末（Done / Retry / Postpone / Fail）の上限。
	cleanupTimeout = 10 * time.Second
)

// NewRunner を作る。
func NewRunner(jobs domain.JobRepository, maxAttempts int) *Runner {
	r := &Runner{jobs: jobs, handlers: map[domain.JobType]Handler{}, maxAttempts: maxAttempts, jitter: randomJitter}
	return r.WithJobTimeout(DefaultJobTimeout)
}

// WithJobTimeout は、job 1つの処理の上限を決める。貸し出し時間（lease）は、それより必ず長くする。
func (r *Runner) WithJobTimeout(d time.Duration) *Runner {
	if d <= 0 {
		d = DefaultJobTimeout
	}
	r.jobTimeout, r.lease = d, d+leaseMargin
	return r
}

// randomJitter は、d に 0〜d/2 のばらつきを足す（混雑のあと、待っていた job が同じ時刻にいっせいに動かないように）。
func randomJitter(d time.Duration) time.Duration {
	if d <= 1 {
		return d
	}
	return d + time.Duration(rand.Int64N(int64(d)/2+1))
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
// ctx が取り消されたら（画面の通信が切れた など）、新しい job は取り出さない。取り出した job は最後まで処理する。
func (r *Runner) RunFor(ctx context.Context, budget time.Duration) (int, error) {
	deadline := time.Now().Add(budget)
	n := 0
	for time.Now().Before(deadline) && ctx.Err() == nil {
		job, ok, err := r.claim(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return n, nil // 取り出す途中で通信が切れた。job は取り出されていない
			}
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

// AIBusyWait は、AI が混んでいたときに job をやり直すまでの待ち時間（これに 0〜半分の長さのばらつきを足す）。
const AIBusyWait = 15 * time.Second

// run は job を1つ処理して、結果を記録する。
// 呼び出し元の通信が切れても処理と後始末が止まらないように、ctx の取り消しは引き継がない
// （引き継ぐと、job が「処理中」のまま貸し出し切れまで止まる）。代わりに job ごとの制限時間を付ける。
func (r *Runner) run(ctx context.Context, job domain.Job) {
	base := context.WithoutCancel(ctx)
	log := slog.With("job_id", job.ID, "type", job.Type, "ref_id", job.RefID)
	// 後始末は、処理の制限時間とは別の context で行う（処理が時間切れでも、結果は必ず記録する）
	settle := func(what string, f func(ctx context.Context) error) {
		c, cancel := context.WithTimeout(base, cleanupTimeout)
		defer cancel()
		if err := f(c); err != nil {
			log.ErrorContext(base, "job "+what+" update failed", "error", err)
		}
	}
	// 貸し出し切れで何度も取り直された job（処理の途中でインスタンスが止まる など）は、あきらめる
	if job.Attempts >= r.maxAttempts {
		log.ErrorContext(base, "job abandoned after repeated lease expiry", "attempts", job.Attempts)
		settle("fail", func(c context.Context) error { return r.jobs.Fail(c, job.ID, "貸し出し切れの繰り返し") })
		return
	}

	start := time.Now()
	jobCtx, cancel := context.WithTimeout(base, r.jobTimeout)
	err := r.handlers[job.Type](jobCtx, job.RefID)
	cancel()
	log = log.With("ms", time.Since(start).Milliseconds())
	switch {
	case err == nil:
		settle("done", func(c context.Context) error { return r.jobs.Done(c, job.ID) })
	case errors.Is(err, usecase.ErrBusy):
		// 上限で待たされただけなので、回数に数えずにあとでやり直す
		settle("postpone", func(c context.Context) error { return r.jobs.Postpone(c, job.ID, r.jitter(usecase.RetryLater)) })
	case errors.Is(err, domain.ErrAIBusy):
		// AI が混んでいるだけなので、回数に数えずに少し待ってやり直す
		log.WarnContext(base, "ai busy, will retry soon", "error", err)
		settle("postpone", func(c context.Context) error { return r.jobs.Postpone(c, job.ID, r.jitter(AIBusyWait)) })
	case errors.Is(err, usecase.ErrNotYet):
		// まだ実行する時刻ではなかった（期限切れの job が少し早く動いた など）。回数に数えずに積み直す
		settle("postpone", func(c context.Context) error { return r.jobs.Postpone(c, job.ID, usecase.NotYetWait(err)) })
	case job.Attempts+1 < r.maxAttempts:
		log.WarnContext(base, "job failed, will retry", "error", err)
		settle("retry", func(c context.Context) error {
			return r.jobs.Retry(c, job.ID, r.jitter(time.Duration(job.Attempts+1)*30*time.Second), err.Error())
		})
	default:
		log.ErrorContext(base, "job failed", "error", err)
		settle("fail", func(c context.Context) error { return r.jobs.Fail(c, job.ID, err.Error()) })
	}
}
