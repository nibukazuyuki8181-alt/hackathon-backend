package mysql

import (
	"context"
	"database/sql"
	"fmt"
)

// inTx は fn を1つのトランザクションで実行する。fn がエラーを返せば取り消す。
func inTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// enqueueJob は jobs に1件積む（worker が取り出して実行する）。
func enqueueJob(ctx context.Context, tx *sql.Tx, jobType string, refID uint64) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO jobs (type, ref_id) VALUES (?, ?)`, jobType, refID); err != nil {
		return fmt.Errorf("enqueue %s: %w", jobType, err)
	}
	return nil
}

// enqueueJobAfter は、after 後に実行する job を積む。
func enqueueJobAfter(ctx context.Context, tx *sql.Tx, jobType string, refID uint64, afterMicros int64) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO jobs (type, ref_id, run_after) VALUES (?, ?, UTC_TIMESTAMP(3) + INTERVAL ? MICROSECOND)`, jobType, refID, afterMicros); err != nil {
		return fmt.Errorf("enqueue %s: %w", jobType, err)
	}
	return nil
}
