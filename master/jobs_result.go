package main

import (
	"ai-cluster/protocol"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

func submitJobResult(
	w http.ResponseWriter,
	r *http.Request,
) {
	credential := bearerToken(r)

	if credential == "" {
		apiError(w, 401, "invalid credential")
		return
	}

	var result protocol.JobResult

	r.Body = http.MaxBytesReader(w, r.Body, protocol.MaxInferenceResultJSONBytes)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&result); err != nil {
		apiError(w, 400, "invalid job result")
		return
	}

	if decoder.Decode(new(any)) != io.EOF {
		apiError(w, 400, "invalid request body")
		return
	}

	if len(result.JobID) != 64 ||
		len(result.Error) > 512 {
		apiError(w, 400, "invalid job metadata")
		return
	}

	switch result.Status {
	case protocol.JobRunning:
		if result.Throughput != nil || result.Runtime != nil || result.Model != nil || result.Inference != nil || result.Error != "" {
			apiError(w, 400, "invalid running state")
			return
		}

	case protocol.JobCompleted, protocol.JobFailed:

	default:
		apiError(w, 400, "invalid job status")
		return
	}

	ctx := r.Context()

	if err := expireJobs(ctx); err != nil {
		apiError(w, 500, "storage error")
		return
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	defer tx.Rollback()

	job, err := scanJob(tx.QueryRowContext(ctx, `
        SELECT j.id, j.type, j.status, j.worker_id,
               j.target_node_id, j.created_at, j.expires_at,
 j.runtime_id, j.catalog_sequence, j.model_id
        FROM jobs j
        JOIN nodes n ON n.id = j.worker_id
        WHERE j.id = ?
        AND n.credential_hash = ?
        AND n.revoked = 0
    `, result.JobID, hashSecret(credential)))

	if errors.Is(err, sql.ErrNoRows) {
		apiError(w, 404, "job unavailable")
		return
	}

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	if job.Type != protocol.JobInference &&
		result.Inference != nil {
		apiError(w, 400, "unexpected inference result")
		return
	}

	switch job.Type {

	case protocol.JobBenchmark:

		if result.Model != nil {
			apiError(w, 400, "unexpected model result")
			return
		}
		if result.Runtime != nil {
			apiError(w, 400, "unexpected runtime result")
			return
		}

	case protocol.JobRuntimeProvision:

		if result.Model != nil {
			apiError(w, 400, "unexpected model result")
			return
		}
		if err := validateRuntimeJobResult(
			job, &result,
		); err != nil {
			apiError(w, 400, err.Error())
			return
		}

	case protocol.JobModelProvision:
		if err := validateModelJobResult(
			job, &result,
		); err != nil {
			apiError(w, 400, err.Error())
			return
		}

	case protocol.JobInference:

		if err := loadInferenceRequest(
			ctx, tx, job,
		); err != nil {
			apiError(w, 500, "storage error")
			return
		}

		if err := validateInferenceJobResult(
			job, &result,
		); err != nil {
			apiError(w, 400, err.Error())
			return
		}

	default:
		apiError(w, 400, "unsupported job type")
		return
	}

	payload, err := json.Marshal(result)

	if err != nil {
		apiError(w, 400, "invalid result encoding")
		return
	}

	// Idempotent terminal result submission.
	if job.Status == protocol.JobCompleted ||
		job.Status == protocol.JobFailed {

		var stored string

		err := tx.QueryRowContext(ctx, `
            SELECT result FROM jobs WHERE id = ?
        `, job.ID).Scan(&stored)

		if err != nil {
			apiError(w, 500, "storage error")
			return
		}

		if stored != string(payload) {
			apiError(w, 409, "job already finalized")
			return
		}

		respond(w, 200, map[string]string{
			"status": "ok",
		})
		return
	}

	if job.Status == protocol.JobExpired ||
		!time.Now().Before(job.ExpiresAt) {
		apiError(w, 409, "job expired")
		return
	}

	if result.Status == protocol.JobRunning {

		if job.Status != protocol.JobDispatched &&
			job.Status != protocol.JobRunning {
			apiError(w, 409, "invalid state transition")
			return
		}

		_, err = tx.ExecContext(ctx, `
            UPDATE jobs SET status = 'running'
            WHERE id = ?
        `, job.ID)

	} else {

		if job.Status != protocol.JobRunning {
			apiError(w, 409, "job not running")
			return
		}

		if job.Type == protocol.JobBenchmark &&
			result.Status == protocol.JobCompleted {

			if result.Throughput == nil ||
				!result.Throughput.Upload.Completed ||
				!result.Throughput.Download.Completed ||
				result.Error != "" {
				apiError(w, 400, "incomplete benchmark result")
				return
			}
		}

		if result.Status == protocol.JobFailed &&
			result.Error == "" {
			apiError(w, 400, "missing failure reason")
			return
		}

		if measurement := result.Throughput; measurement != nil {

			if measurement.NodeID != job.TargetNodeID ||
				!validNetworkAddress(measurement.Address) ||
				measurement.MeasuredAt.IsZero() ||
				measurement.MeasuredAt.After(
					time.Now().Add(5*time.Minute),
				) {
				apiError(w, 400, "invalid benchmark destination")
				return
			}

			if err := validateTransfer(
				measurement.Upload,
			); err != nil {
				apiError(w, 400, err.Error())
				return
			}

			if err := validateTransfer(
				measurement.Download,
			); err != nil {
				apiError(w, 400, err.Error())
				return
			}
		}

		_, err = tx.ExecContext(ctx, `
            UPDATE jobs
            SET status = ?, result = ?, finished_at = ?
            WHERE id = ?
        `,
			result.Status,
			string(payload),
			time.Now().Unix(),
			job.ID,
		)
	}

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	if err := storePerformanceProfile(
		ctx, tx, job, &result,
	); err != nil {
		apiError(w, 500, "performance storage error")
		return
	}

	if err := storePerformanceObservation(
		ctx, tx, job, &result,
	); err != nil {
		apiError(w, 500, "performance observation storage error")
		return
	}

	if err := tx.Commit(); err != nil {
		apiError(w, 500, "storage error")
		return
	}

	w.Header().Set("Cache-Control", "no-store")

	respond(w, 200, map[string]string{
		"status": "ok",
	})
}
