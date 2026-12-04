package main

import (
	"context"
	"database/sql"
	"time"
)

// Only canonical inference benchmarks are eligible
// for background scheduling and preemption.

const performanceBenchmarkSQL = `
    CASE
        WHEN json_valid(inference_request)
        THEN COALESCE(
            json_extract(
                inference_request,
                '$.benchmark_profile'
            ), ''
        )
        ELSE ''
    END != ''
`

func foregroundInferencePending(
	ctx context.Context,
	tx *sql.Tx,
) (bool, error) {

	if foregroundAdmissionWaiters.Load() > 0 {
		return true, nil
	}

	var count int

	err := tx.QueryRowContext(ctx, `
        SELECT COUNT(*)
        FROM jobs
        WHERE type = 'inference'
        AND status IN ('queued', 'dispatched', 'running')
        AND expires_at > ?
        AND cancel_requested = 0
        AND NOT (`+performanceBenchmarkSQL+`)
    `, time.Now().Unix()).Scan(&count)

	return count > 0, err
}
