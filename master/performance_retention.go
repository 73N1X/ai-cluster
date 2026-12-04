package main

import (
	"context"
	"database/sql"
	"time"
)

const (
	performanceObservationRetention = 7 * 24 * time.Hour
	performanceRetentionBatchSize   = 1024
)

func prunePerformanceObservations(
	ctx context.Context,
	tx *sql.Tx,
	now time.Time,
) (int64, error) {

	result, err := tx.ExecContext(ctx, `
        DELETE FROM performance_observations
        WHERE job_id IN (
            SELECT job_id
            FROM performance_observations
            WHERE measured_at < ?
            ORDER BY measured_at ASC, job_id ASC
            LIMIT ?
        )
    `,
		now.Add(-performanceObservationRetention).Unix(),
		performanceRetentionBatchSize,
	)

	if err != nil {
		return 0, err
	}

	return result.RowsAffected()
}
