package main

import (
	"ai-cluster/protocol"
	"context"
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

	var request inferenceAdmissionRequest

	r.Body = http.MaxBytesReader(
		w, r.Body, protocol.MaxInferenceRequestJSONBytes,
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

	if request.Inference != nil && request.Inference.Stream {
		apiError(w, 400, "streaming requires chat completions API")
		return
	}

	job, admissionErr := admitInferenceJob(
		r.Context(), request,
	)

	if admissionErr != nil {
		apiError(w, admissionErr.Status, admissionErr.Message)
		return
	}

	job.Inference = nil
	respond(w, 201, job)
}

type inferenceAdmissionRequest struct {
	WorkerID  string                     `json:"worker_id"`
	ModelID   string                     `json:"model_id"`
	Inference *protocol.InferenceRequest `json:"inference"`
}

type inferenceAdmissionError struct {
	Status    int
	Message   string
	Retryable bool
}

func newInferenceAdmissionError(
	status int,
	message string,
) *inferenceAdmissionError {
	return &inferenceAdmissionError{
		Status:  status,
		Message: message,
	}
}

func admitInferenceJobOnce(
	ctx context.Context,
	request inferenceAdmissionRequest,
) (*protocol.Job, *inferenceAdmissionError) {

	if !inferenceJobsEnabled() {
		return nil, newInferenceAdmissionError(
			503, "inference jobs disabled",
		)
	}

	automatic := request.WorkerID == "auto"

	if automatic && !automaticInferenceEnabled() {
		return nil, newInferenceAdmissionError(503, "automatic inference disabled")
	}

	if (!automatic && !telemetryNodeID.MatchString(
		request.WorkerID,
	)) || request.ModelID == "" ||
		len(request.ModelID) > 128 {

		return nil, newInferenceAdmissionError(400, "invalid inference target")
	}

	if err := protocol.ValidateInferenceRequest(
		request.Inference,
	); err != nil {
		return nil, newInferenceAdmissionError(400, err.Error())
	}

	sharded :=
		len(request.Inference.ShardGPUUUIDs) != 0

	if request.Inference.ShardPlan != nil {

		return nil, newInferenceAdmissionError(400, "client cannot authorize shard plan")
	}

	if sharded {

		if !localModelShardingEnabled() {

			return nil, newInferenceAdmissionError(503, "local model sharding disabled")
		}

		if automatic {

			return nil, newInferenceAdmissionError(400, "automatic sharding unavailable")
		}
	}

	if automatic &&
		(request.Inference.Backend != "" ||
			request.Inference.RuntimeID != "" ||
			request.Inference.GPUUUID != "" ||
			request.Inference.BenchmarkProfile != "") {

		return nil, newInferenceAdmissionError(400, "automatic inference cannot specify device, backend, runtime or benchmark")
	}

	if masterModelCatalog == nil {
		return nil, newInferenceAdmissionError(503, "model catalog unavailable")
	}

	if err := expireJobs(ctx); err != nil {
		return nil, newInferenceAdmissionError(500, "storage error")
	}

	tx, err := db.BeginTx(ctx, nil)

	if err != nil {
		return nil, newInferenceAdmissionError(500, "storage error")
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

				waiting, preemptErr := preemptBlockingPerformance(
					ctx,
					tx,
					request.ModelID,
					masterModelCatalog.Sequence,
					request.Inference,
				)

				if preemptErr != nil {
					return nil, newInferenceAdmissionError(
						500, "benchmark preemption failed",
					)
				}

				if waiting {

					if err := tx.Commit(); err != nil {
						return nil, newInferenceAdmissionError(
							500, "benchmark preemption storage error",
						)
					}

					return nil, newInferenceAdmissionError(
						409, performanceAdmissionPending,
					)
				}

				pending, pendingErr := inferenceCompletionPending(
					ctx,
					tx,
					request.ModelID,
					masterModelCatalog.Sequence,
					request.Inference,
					time.Now().UTC(),
				)

				if pendingErr != nil {
					return nil, newInferenceAdmissionError(
						500, "scheduler transition lookup failed",
					)
				}

				rejection := newInferenceAdmissionError(
					409, inferenceNoEligibleWorker,
				)

				rejection.Retryable = pending

				return nil, rejection
			}

			if shardErr != nil {
				return nil, newInferenceAdmissionError(500, "sharding scheduler error")
			}

			shardAssignment = selected

			request.WorkerID = selected.WorkerID
			request.Inference = selected.Request

			sharded = true

		} else if err != nil {

			return nil, newInferenceAdmissionError(500, "scheduler error")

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
		return nil, newInferenceAdmissionError(409, "worker unavailable")
	}

	id, err := generateSecret()

	if err != nil {
		return nil, newInferenceAdmissionError(500, "job generation failed")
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

			return nil, newInferenceAdmissionError(409, err.Error())
		}

		job.Inference.ShardPlan = plan

		shardResources, err =
			protocol.InferenceShardResources(plan)

		if err != nil {

			return nil, newInferenceAdmissionError(500, "invalid authorized shard plan")
		}

		job.GPUResourceID = shardResources[0]

		if !shardedInferenceJobCompatible(worker, &job) {

			return nil, newInferenceAdmissionError(409, "worker not ready for sharding")
		}

	} else {

		if !inferenceJobCompatible(worker, &job) {

			return nil, newInferenceAdmissionError(409, "worker not ready for requested inference")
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
		return nil, newInferenceAdmissionError(500, "storage error")
	}

	if !available {
		return nil, newInferenceAdmissionError(409, "worker or GPU resource busy")
	}

	payload, err := json.Marshal(job.Inference)

	if err != nil || len(payload) > protocol.MaxInferenceRequestJSONBytes {
		return nil, newInferenceAdmissionError(400, "invalid inference encoding")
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
		return nil, newInferenceAdmissionError(500, "job storage failed")
	}

	if sharded {

		if err := reserveAdditionalGPUResources(
			ctx,
			tx,
			job.ID,
			job.GPUResourceID,
			shardResources,
		); err != nil {

			return nil, newInferenceAdmissionError(500, "GPU group reservation failed")
		}

		if err := verifyInferenceShardReservations(
			ctx, tx, &job,
		); err != nil {

			return nil, newInferenceAdmissionError(500, "GPU group verification failed")
		}
	}

	var streamSession *inferenceStreamSession

	if job.Inference.Stream {
		streamSession, err = registerInferenceStream(
			job.ID, job.WorkerID,
		)

		if err != nil {
			return nil, newInferenceAdmissionError(
				503, "stream capacity unavailable",
			)
		}
	}

	if err := tx.Commit(); err != nil {
		if streamSession != nil {
			unregisterInferenceStream(
				job.ID, streamSession,
			)
		}

		return nil, newInferenceAdmissionError(
			500, "storage error",
		)
	}

	if assignment != nil {

		log.Printf(
			"Automatic inference assigned: job=%s | worker=%s | gpu=%s | backend=%s | runtime=%s | physical=%s | resident=%t | measured=%t | estimated_ms=%.2f | performance_source=%s | samples=%d",
			job.ID,
			assignment.WorkerID,
			assignment.GPUUUID,
			assignment.Backend,
			assignment.RuntimeID,
			assignment.PhysicalKey,
			assignment.Resident,
			assignment.Measured,
			assignment.EstimatedMS,
			assignment.PerformanceSource,
			assignment.PerformanceSamples,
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

	return &job, nil
}
