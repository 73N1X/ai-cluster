package main

import (
	"ai-cluster/protocol"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

func controlDistributedInference(
	w http.ResponseWriter,
	r *http.Request,
) {

	w.Header().Set("Cache-Control", "no-store")

	credential := bearerToken(r)

	if credential == "" {
		apiError(w, 401, "invalid credential")
		return
	}

	var request protocol.DistributedInferenceControl

	r.Body = http.MaxBytesReader(
		w, r.Body, 65536,
	)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&request); err != nil ||
		decoder.Decode(new(any)) != io.EOF ||
		len(request.JobID) != 64 ||
		len(request.Error) > 512 {

		apiError(w, 400, "invalid distributed control")
		return
	}

	if request.Action != protocol.DistributedActionFinish &&
		request.Result != nil {

		apiError(w, 400, "unexpected distributed result")
		return
	}

	if request.Action != protocol.DistributedActionFailed &&
		request.Error != "" {

		apiError(w, 400, "unexpected distributed error")
		return
	}

	ctx := r.Context()

	tx, err := db.BeginTx(ctx, nil)

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	defer tx.Rollback()

	job, err := scanJob(tx.QueryRowContext(ctx, `
        SELECT j.id, j.type, j.status,
               j.worker_id, j.target_node_id,
               j.created_at, j.expires_at,
               j.runtime_id, j.catalog_sequence, j.model_id
        FROM jobs j
        WHERE j.id = ?
          AND j.type = 'distributed_inference'
          AND EXISTS (
              SELECT 1
              FROM nodes n
              WHERE n.credential_hash = ?
                AND n.revoked = 0
                AND n.id IN (
                    j.worker_id, j.target_node_id
                )
          )
    `, request.JobID, hashSecret(credential)))

	if errors.Is(err, sql.ErrNoRows) {
		apiError(w, 404, "distributed session unavailable")
		return
	}

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	var nodeID string

	err = tx.QueryRowContext(ctx, `
        SELECT id
        FROM nodes
        WHERE credential_hash = ?
          AND revoked = 0
    `, hashSecret(credential)).Scan(&nodeID)

	if err != nil {
		apiError(w, 403, "distributed worker unavailable")
		return
	}

	participant := nodeID == job.TargetNodeID
	coordinator := nodeID == job.WorkerID

	if !participant && !coordinator {
		apiError(w, 403, "invalid distributed role")
		return
	}

	var state string
	var stop int
	var storedResult string

	err = tx.QueryRowContext(ctx, `
        SELECT participant_state,
               stop_requested,
               coordinator_result
        FROM distributed_inference_sessions
        WHERE job_id = ?
    `, job.ID).Scan(
		&state, &stop, &storedResult,
	)

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	if job.Status == protocol.JobCompleted ||
		job.Status == protocol.JobFailed ||
		job.Status == protocol.JobExpired ||
		!time.Now().Before(job.ExpiresAt) {

		respond(w, 200,
			protocol.DistributedInferenceControlResponse{
				Status: "ok",
				Stop:   true,
			},
		)

		return
	}

	switch request.Action {

	case protocol.DistributedActionPoll:

		// Polling is valid for either assigned role.

	case protocol.DistributedActionReady:

		if !participant ||
			(state != "dispatched" &&
				state != "ready") ||
			stop != 0 {

			apiError(w, 409, "invalid participant readiness")
			return
		}

		state = "ready"

	case protocol.DistributedActionRunning:

		if !coordinator ||
			state != "ready" ||
			stop != 0 ||
			job.Status != protocol.JobDispatched {

			apiError(w, 409, "invalid coordinator start")
			return
		}

		job.Status = protocol.JobRunning

	case protocol.DistributedActionFinish:

		if !coordinator ||
			job.Status != protocol.JobRunning ||
			request.Result == nil {

			apiError(w, 409, "invalid coordinator completion")
			return
		}

		if err := validateDistributedCoordinatorResult(
			ctx, tx, job, request.Result,
		); err != nil {

			apiError(w, 400, err.Error())
			return
		}

		payload, err := json.Marshal(request.Result)

		if err != nil {
			apiError(w, 400, "invalid result encoding")
			return
		}

		if storedResult != "" &&
			storedResult != string(payload) {

			apiError(w, 409, "coordinator result conflict")
			return
		}

		storedResult = string(payload)
		stop = 1

	case protocol.DistributedActionStopped:

		if !participant ||
			stop == 0 {

			apiError(w, 409, "unexpected participant stop")
			return
		}

		state = "stopped"

	case protocol.DistributedActionFailed:

		if strings.TrimSpace(request.Error) == "" {
			apiError(w, 400, "missing failure reason")
			return
		}

		if participant {
			state = "failed"
		}

		failure := protocol.JobResult{
			JobID:  job.ID,
			Status: protocol.JobFailed,
			Error:  request.Error,
		}

		payload, err := json.Marshal(failure)

		if err != nil {
			apiError(w, 400, "invalid failure encoding")
			return
		}

		if storedResult == "" {
			storedResult = string(payload)
		}

		stop = 1

	default:

		apiError(w, 400, "unknown distributed action")
		return
	}

	if _, err := tx.ExecContext(ctx, `
        UPDATE distributed_inference_sessions
        SET participant_state = ?,
            stop_requested = ?,
            coordinator_result = ?
        WHERE job_id = ?
    `, state, stop, storedResult, job.ID); err != nil {

		apiError(w, 500, "distributed state storage error")
		return
	}

	if state == "stopped" &&
		storedResult != "" {

		var result protocol.JobResult

		if err := json.Unmarshal(
			[]byte(storedResult), &result,
		); err != nil {

			apiError(w, 500, "stored result invalid")
			return
		}

		job.Status = result.Status

		_, err = tx.ExecContext(ctx, `
            UPDATE jobs
            SET status = ?,
                result = ?,
                finished_at = ?
            WHERE id = ?
        `,
			job.Status,
			storedResult,
			time.Now().Unix(),
			job.ID,
		)

	} else {

		_, err = tx.ExecContext(ctx, `
            UPDATE jobs
            SET status = ?
            WHERE id = ?
        `, job.Status, job.ID)
	}

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	if err := tx.Commit(); err != nil {
		apiError(w, 500, "storage error")
		return
	}

	respond(w, 200,
		protocol.DistributedInferenceControlResponse{
			Status: "ok",
			Stop:   stop != 0,
		},
	)
}
