package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

const performancePreemptedReason = "Performance benchmark preempted by foreground inference"

func requestPerformancePreemption(
	ctx context.Context,
	tx *sql.Tx,
	workerID string,
	jobID string,
) (bool, error) {

	result, err := json.Marshal(protocol.JobResult{
		JobID:  jobID,
		Status: protocol.JobFailed,
		Error:  performancePreemptedReason,
	})

	if err != nil {
		return false, err
	}

	updated, err := tx.ExecContext(ctx, `
        UPDATE jobs

        SET cancel_requested = 1,

            result = CASE
                WHEN status = 'queued' THEN ?
                ELSE result
            END,

            finished_at = CASE
                WHEN status = 'queued' THEN ?
                ELSE finished_at
            END,

            status = CASE
                WHEN status = 'queued' THEN 'failed'
                ELSE status
            END

        WHERE id = ?
        AND worker_id = ?
        AND type = 'inference'
        AND status IN ('queued', 'dispatched', 'running')
        AND cancel_requested = 0
        AND expires_at > ?
        AND (`+performanceBenchmarkSQL+`)
    `,
		string(result),
		time.Now().Unix(),
		jobID,
		workerID,
		time.Now().Unix(),
	)

	if err != nil {
		return false, err
	}

	affected, err := updated.RowsAffected()

	return affected != 0, err
}
