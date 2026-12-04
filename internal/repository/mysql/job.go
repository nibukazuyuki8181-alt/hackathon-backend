package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// JobRepository は domain.JobRepository の MySQL 実装。
// 複数のインスタンスや、tick と画面の定期更新が同時に取り出しても、SKIP LOCKED で同じ job を二重に処理しない。
type JobRepository struct {
	db *sql.DB
}

// NewJobRepository を作る。
func NewJobRepository(db *sql.DB) *JobRepository { return &JobRepository{db: db} }

// Claim は実行できる job を1つ取り出す。
func (r *JobRepository) Claim(ctx context.Context, types []domain.JobType, lease time.Duration) (domain.Job, bool, error) {
	if len(types) == 0 {
		return domain.Job{}, false, nil
	}
	args := make([]any, 0, len(types)+1)
	for _, t := range types {
		args = append(args, string(t))
	}
	var job domain.Job
	found := false
	err := inTx(ctx, r.db, func(tx *sql.Tx) error {
		var t, status string
		err := tx.QueryRowContext(ctx, `
			SELECT id, type, ref_id, attempts, status FROM jobs
			WHERE type IN (?`+strings.Repeat(",?", len(types)-1)+`)
			  AND ((status = 'pending' AND run_after <= UTC_TIMESTAMP(3))
			    OR (status = 'running' AND locked_until < UTC_TIMESTAMP(3)))
			ORDER BY run_after, id
			LIMIT 1
			FOR UPDATE SKIP LOCKED`, args...).Scan(&job.ID, &t, &job.RefID, &job.Attempts, &status)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("claim job: %w", err)
		}
		job.Type = domain.JobType(t)
		// 処理中のまま貸し出しが切れた job を取り直すときは、失敗と同じように回数に数える
		// （処理の途中で止まる job が、いつまでも取り直され続けないように）
		reclaimed := 0
		if status == "running" {
			reclaimed = 1
			job.Attempts++
		}
		if _, err := tx.ExecContext(ctx, `UPDATE jobs SET status = 'running', attempts = attempts + ?, locked_until = UTC_TIMESTAMP(3) + INTERVAL ? MICROSECOND WHERE id = ?`,
			reclaimed, lease.Microseconds(), job.ID); err != nil {
			return fmt.Errorf("lock job: %w", err)
		}
		found = true
		return nil
	})
	return job, found, err
}

// Done は job を終わったことにする。
func (r *JobRepository) Done(ctx context.Context, id uint64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE jobs SET status = 'done', locked_until = NULL WHERE id = ?`, id)
	return err
}

// Retry は、after 後にもう一度実行する。
func (r *JobRepository) Retry(ctx context.Context, id uint64, after time.Duration, reason string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE jobs SET status = 'pending', attempts = attempts + 1, locked_until = NULL,
		run_after = UTC_TIMESTAMP(3) + INTERVAL ? MICROSECOND, last_error = ? WHERE id = ?`, after.Microseconds(), truncateStr(reason, 500), id)
	return err
}

// Postpone は、回数に数えずに after 後へ延ばす。
func (r *JobRepository) Postpone(ctx context.Context, id uint64, after time.Duration) error {
	_, err := r.db.ExecContext(ctx, `UPDATE jobs SET status = 'pending', locked_until = NULL, run_after = UTC_TIMESTAMP(3) + INTERVAL ? MICROSECOND WHERE id = ?`, after.Microseconds(), id)
	return err
}

// Fail は job をあきらめる。
func (r *JobRepository) Fail(ctx context.Context, id uint64, reason string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE jobs SET status = 'failed', attempts = attempts + 1, locked_until = NULL, last_error = ? WHERE id = ?`, truncateStr(reason, 500), id)
	return err
}

// Enqueue は job を1件積む。
func (r *JobRepository) Enqueue(ctx context.Context, t domain.JobType, refID uint64, after time.Duration) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO jobs (type, ref_id, run_after) VALUES (?, ?, UTC_TIMESTAMP(3) + INTERVAL ? MICROSECOND)`, string(t), refID, after.Microseconds())
	return err
}

func truncateStr(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
