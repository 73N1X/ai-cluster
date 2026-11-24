package main

import (
	"ai-cluster/protocol"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"time"
)

func createInferenceJob(
	w http.ResponseWriter,
	r *http.Request,
) {

	w.Header().Set("Cache-Control", "no-store")

	if !inferenceJobsEnabled() {
		apiError(w, 503, "inference jobs disabled")
		return
	}

	var request struct {
		WorkerID string `json:"worker_id"`
		ModelID  string `json:"model_id"`

		Inference *protocol.InferenceRequest `json:"inference"`
	}

	r.Body = http.MaxBytesReader(
		w, r.Body, 32768,
	)

	decoder := json.NewDecoder(r.Body)

	decoder.DisallowUnknownFields()

	if err := decoder.Decode(
		&request,
	); err != nil {
		apiError(w, 400, "invalid inference request")
		return
	}

	if decoder.Decode(new(any)) != io.EOF {
		apiError(w, 400, "invalid request body")
		return
	}

	automatic := request.WorkerID == "auto"

	if automatic && !automaticInferenceEnabled() {
		apiError(w, 503, "automatic inference disabled")
		return
	}

	if (!automatic && !telemetryNodeID.MatchString(
		request.WorkerID,
	)) || request.ModelID == "" ||
		len(request.ModelID) > 128 {

		apiError(w, 400, "invalid inference target")
		return
	}

	if err := protocol.ValidateInferenceRequest(
		request.Inference,
	); err != nil {
		apiError(w, 400, err.Error())
		return
	}

	sharded :=
		len(request.Inference.ShardGPUUUIDs) != 0

	if request.Inference.ShardPlan != nil {

		apiError(w, 400, "client cannot authorize shard plan")
		return
	}

	if sharded {

		if !localModelShardingEnabled() {

			apiError(w, 503, "local model sharding disabled")
			return
		}

		if automatic {

			apiError(w, 400, "automatic sharding unavailable")
			return
		}
	}

	if automatic &&
		(request.Inference.Backend != "" ||
			request.Inference.RuntimeID != "" ||
			request.Inference.GPUUUID != "" ||
			request.Inference.BenchmarkProfile != "") {

		apiError(
			w, 400,
			"automatic inference cannot specify device, backend, runtime or benchmark",
		)

		return
	}

	if masterModelCatalog == nil {
		apiError(w, 503, "model catalog unavailable")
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

	var assignment *inferenceCandidate
	var shardAssignment *inferenceShardCandidate

	if automatic {

		candidate, err := selectAutomaticInference(
			ctx,
			tx,
			request.ModelID,
			masterModelCatalog.Sequence,
			request.Inference,
		)

		if errors.Is(err, errNoInferenceCandidate) {

			selected, shardErr :=
				selectAutomaticInferenceShard(
					ctx,
					tx,
					request.ModelID,
					masterModelCatalog.Sequence,
					request.Inference,
				)

			if errors.Is(
				shardErr, errNoInferenceCandidate,
			) {

				apiError(
					w, 409,
					"no eligible inference worker",
				)

				return
			}

			if shardErr != nil {
				apiError(w, 500, "sharding scheduler error")
				return
			}

			shardAssignment = selected

			request.WorkerID = selected.WorkerID
			request.Inference = selected.Request

			sharded = true

		} else if err != nil {

			apiError(w, 500, "scheduler error")
			return

		} else {

			assignment = &candidate

			request.WorkerID = candidate.WorkerID

			request.Inference = inferenceCandidateRequest(
				candidate,
				request.Inference,
			)
		}
	}

	worker, err := loadJobNode(
		ctx, tx, request.WorkerID,
	)

	if err != nil {
		apiError(w, 409, "worker unavailable")
		return
	}

	id, err := generateSecret()

	if err != nil {
		apiError(w, 500, "job generation failed")
		return
	}

	now := time.Now().UTC().Truncate(time.Second)

	job := protocol.Job{
		ID:     id,
		Type:   protocol.JobInference,
		Status: protocol.JobQueued,

		WorkerID:     request.WorkerID,
		TargetNodeID: request.WorkerID,

		ModelID: request.ModelID,

		CatalogSequence: masterModelCatalog.Sequence,

		Inference: request.Inference,

		CreatedAt: now,
		ExpiresAt: now.Add(12 * time.Minute),
	}

	var shardResources []string

	if sharded {

		var plan *protocol.InferenceShardPlan
		var err error

		if shardAssignment != nil {

			plan = shardAssignment.Plan

		} else {

			plan, err = authorizeInferenceShardPlan(
				worker,
				job.ModelID,
				job.CatalogSequence,
				job.Inference,
			)
		}

		if err != nil {

			apiError(w, 409, err.Error())
			return
		}

		job.Inference.ShardPlan = plan

		shardResources, err =
			protocol.InferenceShardResources(plan)

		if err != nil {

			apiError(w, 500, "invalid authorized shard plan")
			return
		}

		job.GPUResourceID = shardResources[0]

		if !shardedInferenceJobCompatible(worker, &job) {

			apiError(w, 409, "worker not ready for sharding")
			return
		}

	} else {

		if !inferenceJobCompatible(worker, &job) {

			apiError(
				w, 409,
				"worker not ready for requested inference",
			)

			return
		}

		job.GPUResourceID = inferenceGPUReservation(
			worker,
			job.Inference,
		)
	}

	reservation := job.GPUResourceID

	// Temporary Worker-wide exclusion for sharded jobs.
	if sharded {
		reservation = ""
	}

	available, err := gpuReservationAvailable(
		ctx,
		tx,
		worker.ID,
		reservation,
	)

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	if !available {
		apiError(w, 409, "worker or GPU resource busy")
		return
	}

	payload, err := json.Marshal(job.Inference)

	if err != nil || len(payload) > 32768 {
		apiError(w, 400, "invalid inference encoding")
		return
	}

	_, err = tx.ExecContext(ctx, `
        INSERT INTO jobs (
            id, type, status, worker_id,
            target_node_id, created_at, expires_at,
            model_id, catalog_sequence, inference_request,
            gpu_resource_id
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
    `,
		job.ID,
		job.Type,
		job.Status,
		job.WorkerID,
		job.TargetNodeID,
		job.CreatedAt.Unix(),
		job.ExpiresAt.Unix(),
		job.ModelID,
		job.CatalogSequence,
		string(payload),
		job.GPUResourceID,
	)

	if err != nil {
		apiError(w, 500, "job storage failed")
		return
	}

	if sharded {

		if err := reserveAdditionalGPUResources(
			ctx,
			tx,
			job.ID,
			job.GPUResourceID,
			shardResources,
		); err != nil {

			apiError(w, 500, "GPU group reservation failed")
			return
		}

		if err := verifyInferenceShardReservations(
			ctx, tx, &job,
		); err != nil {

			apiError(w, 500, "GPU group verification failed")
			return
		}
	}

	if err := tx.Commit(); err != nil {
		apiError(w, 500, "storage error")
		return
	}

	if assignment != nil {

		log.Printf(
			"Automatic inference assigned: job=%s | worker=%s | gpu=%s | backend=%s | runtime=%s | physical=%s | resident=%t | measured=%t | estimated_ms=%.2f",
			job.ID,
			assignment.WorkerID,
			assignment.GPUUUID,
			assignment.Backend,
			assignment.RuntimeID,
			assignment.PhysicalKey,
			assignment.Resident,
			assignment.Measured,
			assignment.EstimatedMS,
		)
	}

	if shardAssignment != nil {

		log.Printf(
			"Automatic sharded inference assigned: job=%s | worker=%s | runtime=%s | GPUs=%d | required_bytes=%d | headroom_bytes=%d",
			job.ID,
			shardAssignment.WorkerID,
			job.Inference.RuntimeID,
			len(shardAssignment.Plan.Allocations),
			shardAssignment.Plan.TotalRequiredBytes,
			shardAssignment.HeadroomBytes,
		)
	}

	// Do not echo the user's prompt unnecessarily.
	job.Inference = nil

	respond(w, 201, job)
}
