package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"os"
	"sort"
	"strings"
)

type inferenceShardCandidate struct {
	WorkerID string
	Request  *protocol.InferenceRequest
	Plan     *protocol.InferenceShardPlan

	FreeBytes     uint64
	HeadroomBytes uint64
}

func automaticModelShardingEnabled() bool {

	return automaticInferenceEnabled() &&
		localModelShardingEnabled() &&
		os.Getenv("CLUSTER_AUTO_MODEL_SHARDING") == "1"
}

func discoverAutomaticShardCandidate(
	node *protocol.Node,
	model *protocol.ModelDistribution,
	sequence uint64,
	request *protocol.InferenceRequest,
) (*inferenceShardCandidate, bool) {

	if !automaticModelShardingEnabled() ||
		node == nil ||
		node.Compute == nil ||
		model == nil ||
		request == nil ||
		request.Backend != "" ||
		request.RuntimeID != "" ||
		request.GPUUUID != "" ||
		request.BenchmarkProfile != "" ||
		request.ShardPlan != nil ||
		len(request.ShardGPUUUIDs) != 0 ||
		protocol.ValidateInferenceRequest(request) != nil {

		return nil, false
	}

	runtime, err := resolveShardingRuntime(
		node, node.Compute.RuntimeID,
	)

	if err != nil {
		return nil, false
	}

	type eligibleDevice struct {
		UUID       string
		ResourceID string
		FreeBytes  uint64
	}

	eligible := make([]eligibleDevice, 0)

	for _, device := range node.Compute.CUDADevices {

		if !protocol.ValidInferenceShardGPUUUID(
			device.UUID,
		) ||
			device.ComputeMajor < runtime.MinComputeMajor ||
			(device.ComputeMajor >= 12 &&
				runtime.CUDAToolkit < 12080) ||
			device.MemoryBytes == 0 ||
			device.MemoryBytes > maxInferenceGPUBytes {

			continue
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
			continue
		}

		free := inferenceCUDAFreeBytes(node, device)

		overhead := uint64(768*1024*1024) +
			uint64(request.ContextTokens)*128*1024

		if free <= overhead {
			continue
		}

		eligible = append(
			eligible,
			eligibleDevice{
				UUID:       device.UUID,
				ResourceID: resourceID,
				FreeBytes:  free,
			},
		)
	}

	if len(eligible) < 2 {
		return nil, false
	}

	sort.Slice(eligible, func(i, j int) bool {

		if eligible[i].FreeBytes !=
			eligible[j].FreeBytes {

			return eligible[i].FreeBytes >
				eligible[j].FreeBytes
		}

		return eligible[i].ResourceID <
			eligible[j].ResourceID
	})

	unique := make([]eligibleDevice, 0)

	seenResources := make(map[string]bool)
	seenUUIDs := make(map[string]bool)

	for _, device := range eligible {

		uuid := strings.ToLower(device.UUID)

		if seenResources[device.ResourceID] ||
			seenUUIDs[uuid] {

			continue
		}

		seenResources[device.ResourceID] = true
		seenUUIDs[uuid] = true

		unique = append(unique, device)
	}

	if len(unique) >
		protocol.MaxInferenceShardDevices {

		unique = unique[:protocol.MaxInferenceShardDevices]
	}

	// The highest free-memory devices maximize capacity
	// for each group size under the current planner.
	for count := 2; count <= len(unique); count++ {

		selected := *request

		selected.Backend = "CUDA"
		selected.RuntimeID = runtime.ID
		selected.GPUUUID = ""

		selected.ShardGPUUUIDs =
			make([]string, 0, count)

		var free uint64

		for _, device := range unique[:count] {

			selected.ShardGPUUUIDs = append(
				selected.ShardGPUUUIDs,
				device.UUID,
			)

			free += device.FreeBytes
		}

		plan, err := authorizeInferenceShardPlan(
			node,
			model.ID,
			sequence,
			&selected,
		)

		if err != nil {
			continue
		}

		if free < plan.TotalRequiredBytes {
			continue
		}

		selected.ShardPlan = plan

		if protocol.ValidateInferenceRequest(
			&selected,
		) != nil {

			continue
		}

		resources, err :=
			protocol.InferenceShardResources(plan)

		if err != nil {
			continue
		}

		job := protocol.Job{
			Type:            protocol.JobInference,
			WorkerID:        node.ID,
			TargetNodeID:    node.ID,
			ModelID:         model.ID,
			CatalogSequence: sequence,
			GPUResourceID:   resources[0],
			Inference:       &selected,
		}

		if !shardedInferenceJobCompatible(
			node, &job,
		) {

			continue
		}

		return &inferenceShardCandidate{
			WorkerID: node.ID,
			Request:  &selected,
			Plan:     plan,

			FreeBytes: free,

			HeadroomBytes: free - plan.TotalRequiredBytes,
		}, true
	}

	return nil, false
}

func betterInferenceShardCandidate(
	candidate *inferenceShardCandidate,
	current *inferenceShardCandidate,
) bool {

	if candidate == nil {
		return false
	}

	if current == nil {
		return true
	}

	if len(candidate.Plan.Allocations) !=
		len(current.Plan.Allocations) {

		return len(candidate.Plan.Allocations) <
			len(current.Plan.Allocations)
	}

	if candidate.HeadroomBytes !=
		current.HeadroomBytes {

		return candidate.HeadroomBytes >
			current.HeadroomBytes
	}

	return candidate.WorkerID < current.WorkerID
}

func selectAutomaticInferenceShard(
	ctx context.Context,
	tx *sql.Tx,
	modelID string,
	sequence uint64,
	request *protocol.InferenceRequest,
) (*inferenceShardCandidate, error) {

	if !automaticModelShardingEnabled() {
		return nil, errNoInferenceCandidate
	}

	model := masterModelDistribution(modelID)

	if model == nil ||
		masterModelCatalog == nil ||
		masterModelCatalog.Sequence != sequence {

		return nil, errNoInferenceCandidate
	}

	rows, err := tx.QueryContext(ctx, `
        SELECT id
        FROM nodes
        WHERE revoked = 0
        ORDER BY id
    `)

	if err != nil {
		return nil, err
	}

	var workerIDs []string

	for rows.Next() {

		var workerID string

		if err := rows.Scan(&workerID); err != nil {
			rows.Close()
			return nil, err
		}

		workerIDs = append(workerIDs, workerID)
	}

	err = rows.Err()
	rows.Close()

	if err != nil {
		return nil, err
	}

	var best *inferenceShardCandidate

	for _, workerID := range workerIDs {

		if err := ctx.Err(); err != nil {
			return nil, err
		}

		node, err := loadJobNode(
			ctx, tx, workerID,
		)

		if err == sql.ErrNoRows {
			continue
		}

		if err != nil {
			return nil, err
		}

		if !inferenceNodeReady(node) ||
			!workerSupportsLocalModelSharding(node) {

			continue
		}

		// Initial implementation requires an idle Worker.
		available, err := gpuReservationAvailable(
			ctx, tx, workerID, "",
		)

		if err != nil {
			return nil, err
		}

		if !available {
			continue
		}

		candidate, found :=
			discoverAutomaticShardCandidate(
				node, model, sequence, request,
			)

		if !found {
			continue
		}

		if betterInferenceShardCandidate(
			candidate, best,
		) {

			best = candidate
		}
	}

	if best == nil {
		return nil, errNoInferenceCandidate
	}

	return best, nil
}
