package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/coder/websocket"
)

func requestInferenceCancellation(
	job *protocol.Job,
) {
	ctx, cancel := context.WithTimeout(
		context.Background(), 5*time.Second,
	)
	defer cancel()

	result, err := json.Marshal(protocol.JobResult{
		JobID:  job.ID,
		Status: protocol.JobFailed,
		Error:  "Client cancelled inference",
	})

	if err != nil {
		return
	}

	updated, err := db.ExecContext(ctx, `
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
        AND type = ?
        AND status IN ('queued', 'dispatched', 'running')
    `,
		string(result),
		time.Now().Unix(),
		job.ID,
		job.WorkerID,
		protocol.JobInference,
	)

	if err != nil {
		log.Printf("Inference cancellation storage failed: job=%s | %v",
			job.ID, err)
		return
	}

	affected, err := updated.RowsAffected()

	if err != nil || affected == 0 {
		return
	}

	log.Printf("Inference cancellation requested: job=%s", job.ID)

	// Best-effort immediate notification.
	// Pending cancellations are also retried by the control loop.
	_ = cancelWorkerInference(ctx, job.WorkerID, job.ID)
}

func deliverPendingInferenceCancellations(
	ctx context.Context,
	workerID string,
	conn *websocket.Conn,
) error {

	rows, err := db.QueryContext(ctx, `
        SELECT id
        FROM jobs
        WHERE worker_id = ?
        AND type = ?
        AND cancel_requested = 1
        AND status IN ('dispatched', 'running')
        AND expires_at > ?
    `,
		workerID,
		protocol.JobInference,
		time.Now().Unix(),
	)

	if err != nil {
		return err
	}

	var jobs []string

	for rows.Next() {
		var id string

		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}

		jobs = append(jobs, id)
	}

	err = rows.Err()
	rows.Close()

	if err != nil {
		return err
	}

	// Never retain a database connection during network writes.
	for _, id := range jobs {
		if err := sendInferenceStreamControl(
			ctx,
			conn,
			protocol.ControlInferenceCancel,
			id,
			0,
		); err != nil {
			return err
		}
	}

	return nil
}
