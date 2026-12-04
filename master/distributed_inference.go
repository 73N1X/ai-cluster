package main

import (
	"ai-cluster/protocol"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

func distributedInferenceEnabled() bool {

	return inferenceJobsEnabled() &&
		multiGPUExecutionEnabled() &&
		os.Getenv("CLUSTER_DISTRIBUTED_INFERENCE") == "1"
}

func distributedInferenceNodeReady(
	node *protocol.Node,
	distribution *protocol.RuntimeDistribution,
) bool {

	return node != nil &&
		distribution != nil &&
		inferenceNodeReady(node) &&
		workerSupportsGPUReservations(node) &&
		node.Capabilities != nil &&
		node.Capabilities.DistributedInference &&
		node.Capabilities.PrivateNetwork &&
		node.Network != nil &&
		node.Network.Connected &&
		validNetworkAddress(node.Network.Address) &&
		node.OS == distribution.OS &&
		node.Arch == distribution.Arch &&
		node.Compute != nil &&
		node.Compute.RuntimeReady &&
		node.Compute.RuntimeID == distribution.ID &&
		node.Compute.CUDAInitialized &&
		node.Compute.CUDADriverAPI >=
			distribution.MinCUDADriverAPI
}

func selectDistributedInferenceDevice(
	node *protocol.Node,
	distribution *protocol.RuntimeDistribution,
	uuid string,
	required uint64,
) (protocol.DistributedInferenceDevice, error) {

	var selected protocol.DistributedInferenceDevice

	if !distributedInferenceNodeReady(
		node, distribution,
	) ||
		!protocol.ValidInferenceShardGPUUUID(uuid) {

		return selected, fmt.Errorf(
			"distributed worker unavailable",
		)
	}

	matches := 0

	for _, device := range node.Compute.CUDADevices {

		if !strings.EqualFold(device.UUID, uuid) {
			continue
		}

		matches++

		if device.ComputeMajor <
			distribution.MinComputeMajor ||
			(device.ComputeMajor >= 12 &&
				distribution.CUDAToolkit < 12080) ||
			device.MemoryBytes < required {

			return selected, fmt.Errorf(
				"incompatible distributed CUDA device",
			)
		}

		free := inferenceCUDAFreeBytes(
			node, device,
		)

		if free < required {

			return selected, fmt.Errorf(
				"insufficient distributed GPU memory",
			)
		}

		resourceID, valid :=
			resolveGPUReservationIdentity(
				node,
				&protocol.InferenceRequest{
					Backend: "CUDA",
					GPUUUID: device.UUID,
				},
			)

		if !valid {
			return selected, fmt.Errorf(
				"ambiguous distributed GPU identity",
			)
		}

		selected = protocol.DistributedInferenceDevice{
			NodeID:     node.ID,
			GPUUUID:    device.UUID,
			ResourceID: resourceID,

			TotalBytes:    device.MemoryBytes,
			FreeBytes:     free,
			RequiredBytes: required,
		}
	}

	if matches != 1 {

		return protocol.DistributedInferenceDevice{},
			fmt.Errorf(
				"missing or ambiguous distributed GPU",
			)
	}

	return selected, nil
}

func createDistributedInferenceJob(
	w http.ResponseWriter,
	r *http.Request,
) {

	w.Header().Set("Cache-Control", "no-store")

	if !distributedInferenceEnabled() {
		apiError(w, 503, "distributed inference disabled")
		return
	}

	var request struct {
		CoordinatorID string `json:"coordinator_id"`
		ParticipantID string `json:"participant_id"`

		CoordinatorGPUUUID string `json:"coordinator_gpu_uuid"`
		ParticipantGPUUUID string `json:"participant_gpu_uuid"`

		RuntimeID string `json:"runtime_id"`
		ModelID   string `json:"model_id"`

		Inference *protocol.InferenceRequest `json:"inference"`
	}

	r.Body = http.MaxBytesReader(
		w, r.Body, 32768,
	)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&request); err != nil ||
		decoder.Decode(new(any)) != io.EOF {

		apiError(w, 400, "invalid distributed request")
		return
	}

	if !protocol.ValidDistributedInferenceNodeID(
		request.CoordinatorID,
	) ||
		!protocol.ValidDistributedInferenceNodeID(
			request.ParticipantID,
		) ||
		request.CoordinatorID == request.ParticipantID ||
		!protocol.ValidInferenceShardGPUUUID(
			request.CoordinatorGPUUUID,
		) ||
		!protocol.ValidInferenceShardGPUUUID(
			request.ParticipantGPUUUID,
		) ||
		strings.EqualFold(
			request.CoordinatorGPUUUID,
			request.ParticipantGPUUUID,
		) {

		apiError(w, 400, "invalid distributed devices")
		return
	}

	if err := protocol.ValidateInferenceRequest(
		request.Inference,
	); err != nil {

		apiError(w, 400, err.Error())
		return
	}

	inference := request.Inference

	if inference == nil ||
		!protocol.LegacyInferenceLimits(inference) ||
		inference.Stream ||
		len(inference.Messages) != 0 ||
		inference.Backend != "" ||
		inference.RuntimeID != "" ||
		inference.GPUUUID != "" ||
		inference.BenchmarkProfile != "" ||
		inference.ShardPlan != nil ||
		len(inference.ShardGPUUUIDs) != 0 {

		apiError(w, 400, "invalid distributed inference options")
		return
	}

	if masterModelCatalog == nil {
		apiError(w, 503, "model catalog unavailable")
		return
	}

	model := masterModelDistribution(
		request.ModelID,
	)

	distribution := masterRuntimeDistribution(
		request.RuntimeID,
	)

	if model == nil ||
		model.DownloadBytes <= 0 ||
		inference.ContextTokens > model.ContextTokens ||
		!protocol.RuntimeSupportsDistributedRPC(
			distribution,
		) {

		apiError(w, 409, "model or RPC runtime unavailable")
		return
	}

	required, err :=
		protocol.DistributedInferenceRequiredBytes(
			uint64(model.DownloadBytes),
			inference.ContextTokens,
		)

	if err != nil {
		apiError(w, 400, err.Error())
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

	coordinator, err := loadJobNode(
		ctx, tx, request.CoordinatorID,
	)

	if err != nil ||
		!distributedInferenceNodeReady(
			coordinator, distribution,
		) {

		apiError(w, 409, "coordinator unavailable")
		return
	}

	participant, err := loadJobNode(
		ctx, tx, request.ParticipantID,
	)

	if err != nil || participant == nil ||
		participant.Compute == nil {

		apiError(w, 409, "participant unavailable")
		return
	}

	participantDistribution := masterRuntimeDistribution(
		participant.Compute.RuntimeID,
	)

	if !protocol.DistributedRPCRuntimesCompatible(
		distribution, participantDistribution,
	) ||
		!distributedInferenceNodeReady(
			participant, participantDistribution,
		) {

		apiError(w, 409, "participant unavailable")
		return
	}

	if coordinator.Network.Address ==
		participant.Network.Address {

		apiError(w, 409, "ambiguous private network identity")
		return
	}

	normalizeModelTelemetry(coordinator)

	modelReady := false

	for _, installed := range coordinator.Compute.Models {

		if installed.ModelID == model.ID &&
			installed.CatalogSequence ==
				masterModelCatalog.Sequence &&
			installed.Installed &&
			installed.Verified {

			modelReady = true
			break
		}
	}

	if !modelReady {
		apiError(w, 409, "coordinator model unavailable")
		return
	}

	local, err := selectDistributedInferenceDevice(
		coordinator,
		distribution,
		request.CoordinatorGPUUUID,
		required,
	)

	if err != nil {
		apiError(w, 409, err.Error())
		return
	}

	remote, err := selectDistributedInferenceDevice(
		participant,
		participantDistribution,
		request.ParticipantGPUUUID,
		required,
	)

	if err != nil {
		apiError(w, 409, err.Error())
		return
	}

	// Reserve both complete Workers for the initial
	// distributed execution implementation.
	for _, id := range []string{
		coordinator.ID,
		participant.ID,
	} {

		available, err := gpuReservationAvailable(
			ctx, tx, id, "",
		)

		if err != nil {
			apiError(w, 500, "storage error")
			return
		}

		if !available {
			apiError(w, 409, "distributed worker busy")
			return
		}
	}

	id, err := generateSecret()

	if err != nil {
		apiError(w, 500, "job generation failed")
		return
	}

	token, err := generateSecret()

	if err != nil {
		apiError(w, 500, "session generation failed")
		return
	}

	now := time.Now().UTC().Truncate(time.Second)

	job := protocol.Job{
		ID: id,

		Type:   protocol.JobDistributedInference,
		Status: protocol.JobQueued,

		WorkerID:     coordinator.ID,
		TargetNodeID: participant.ID,

		ModelID:   model.ID,
		RuntimeID: distribution.ID,

		CatalogSequence: masterModelCatalog.Sequence,

		CreatedAt: now,

		ExpiresAt: now.Add(
			protocol.DistributedInferenceJobLifetime,
		),
	}

	session := distributedInferenceSession{

		Token:   token,
		Request: inference,

		Plan: protocol.DistributedInferencePlan{
			ParticipantRuntimeID: participantDistribution.ID,
			RuntimeID:            distribution.ID,
			ModelBytes:           uint64(model.DownloadBytes),

			ContextTokens: inference.ContextTokens,

			Coordinator: local,
			Participant: remote,
		},
	}

	if err := validateDistributedInferenceSession(
		&job, &session,
	); err != nil {

		apiError(w, 409, err.Error())
		return
	}

	_, err = tx.ExecContext(ctx, `
        INSERT INTO jobs (
            id, type, status,
            worker_id, target_node_id,
            created_at, expires_at,
            runtime_id, model_id, catalog_sequence
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
    `,
		job.ID,
		job.Type,
		job.Status,

		job.WorkerID,
		job.TargetNodeID,

		job.CreatedAt.Unix(),
		job.ExpiresAt.Unix(),

		job.RuntimeID,
		job.ModelID,
		job.CatalogSequence,
	)

	if err != nil {
		apiError(w, 500, "distributed reservation failed")
		return
	}

	if err := storeDistributedInferenceSession(
		ctx, tx, &job, &session,
	); err != nil {

		apiError(w, 500, "distributed session storage failed")
		return
	}

	if err := tx.Commit(); err != nil {

		apiError(w, 500, "storage error")
		return
	}

	// Do not expose the session token or user prompt.
	respond(w, 201, job)
}
