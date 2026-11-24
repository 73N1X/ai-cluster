package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"fmt"
)

func gpuReservationAvailable(
	ctx context.Context,
	tx *sql.Tx,
	workerID string,
	resourceID string,
) (bool, error) {

	if resourceID != "" &&
		!protocol.ValidGPUResourceID(resourceID) {

		return false, fmt.Errorf(
			"invalid GPU reservation identity",
		)
	}

	var active int

	err := tx.QueryRowContext(ctx, `
        SELECT COUNT(*)
        FROM jobs

        WHERE status IN (
            'queued',
            'dispatched',
            'running'
        )

        AND (
            worker_id = ?
            OR target_node_id = ?
        )

        AND (
            ? = ''
            OR gpu_resource_id = ''

            OR COALESCE(
                json_array_length(
                    CASE
                        WHEN json_valid(inference_request)
                        THEN inference_request
                        ELSE '{}'
                    END,
                    '$.shard_gpu_uuids'
                ),
                0
            ) >= 2
            OR gpu_resource_id = ?

            OR EXISTS (
                SELECT 1
                FROM job_gpu_reservations member
                WHERE member.job_id = jobs.id
                AND member.resource_id = ?
            )

            OR worker_id != ?
            OR target_node_id != ?
        )
    `,
		workerID,
		workerID,
		resourceID,
		resourceID,
		resourceID,
		workerID,
		workerID,
	).Scan(&active)

	if err != nil {
		return false, err
	}

	return active == 0, nil
}
