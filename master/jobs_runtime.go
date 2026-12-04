package main

import (
	"ai-cluster/protocol"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

const runtimeJobTimeout = 2 * time.Hour

func runtimeNodeEligible(
	node *protocol.Node,
) bool {

	if node != nil &&
		node.Compute != nil &&
		node.Compute.RuntimeRecoveryPending {

		return false
	}

	return node != nil &&
		time.Since(node.LastSeen) <= NodeTimeout &&
		node.Capabilities != nil &&
		node.Capabilities.RuntimeProvision &&
		node.Network != nil &&
		node.Network.Connected &&
		validNetworkAddress(node.Network.Address)
}

func runtimeNodeReady(
	node *protocol.Node,
) bool {
	if !runtimeNodeEligible(node) {
		return false
	}

	_, err := selectNodeRuntime(node)

	return err == nil
}

func runtimeJobCompatible(
	node *protocol.Node,
	runtimeID string,
	sequence uint64,
) bool {
	if !runtimeNodeEligible(node) ||
		masterRuntimeCatalog == nil ||
		sequence != masterRuntimeCatalog.Sequence {
		return false
	}

	distribution := masterRuntimeDistribution(
		runtimeID,
	)

	if !workerSupportsRuntimeCatalog(
		node,
		masterRuntimeCatalog,
	) {
		return false
	}

	if !workerSupportsRuntimeBackend(
		node,
		distribution,
	) {
		return false
	}

	if distribution == nil ||
		!protocol.RuntimeHardwareCompatible(
			distribution,
			node.Compute,
			node.OS,
			node.Arch,
		) {
		return false
	}

	if node.Compute.RuntimeReady &&
		node.Compute.RuntimeID == runtimeID {
		return true
	}

	return protocol.RuntimeStorageCompatible(
		distribution,
		node.Compute,
	)
}

func createRuntimeJob(
	w http.ResponseWriter,
	r *http.Request,
) {
	var request struct {
		WorkerID        string `json:"worker_id"`
		RuntimeID       string `json:"runtime_id"`
		CatalogSequence uint64 `json:"catalog_sequence"`
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&request); err != nil {
		apiError(w, 400, "invalid runtime request")
		return
	}

	if decoder.Decode(new(any)) != io.EOF {
		apiError(w, 400, "invalid request body")
		return
	}

	if !telemetryNodeID.MatchString(request.WorkerID) {
		apiError(w, 400, "invalid worker ID")
		return
	}

	if masterRuntimeCatalog == nil {
		apiError(w, 503, "runtime catalog unavailable")
		return
	}

	if request.CatalogSequence !=
		masterRuntimeCatalog.Sequence {
		apiError(w, 400, "runtime catalog sequence mismatch")
		return
	}

	// An empty runtime ID requests automatic selection.
	if request.RuntimeID != "" &&
		masterRuntimeDistribution(request.RuntimeID) == nil {
		apiError(w, 400, "runtime not authorized")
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

	worker, err := loadJobNode(
		ctx, tx, request.WorkerID,
	)

	if err != nil ||
		!runtimeNodeEligible(worker) {
		apiError(w, 409, "worker not eligible for runtime")
		return
	}

	if request.RuntimeID == "" {
		selected, err := selectNodeRuntime(worker)

		if err != nil {
			apiError(w, 409, "no compatible runtime")
			return
		}

		request.RuntimeID = selected.ID
	}

	if !runtimeJobCompatible(
		worker,
		request.RuntimeID,
		request.CatalogSequence,
	) {
		apiError(w, 409, "runtime incompatible with worker")
		return
	}

	var active int

	err = tx.QueryRowContext(ctx, `
        SELECT COUNT(*) FROM jobs
        WHERE status IN ('queued', 'dispatched', 'running')
        AND (
            worker_id = ?
            OR target_node_id = ?
        )
    `,
		request.WorkerID,
		request.WorkerID,
	).Scan(&active)

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	if active != 0 {
		apiError(w, 409, "worker busy")
		return
	}

	id, err := generateSecret()

	if err != nil {
		apiError(w, 500, "job generation failed")
		return
	}

	now := time.Now().UTC()

	job := protocol.Job{
		ID:     id,
		Type:   protocol.JobRuntimeProvision,
		Status: protocol.JobQueued,

		WorkerID: request.WorkerID,

		// Single-node job.
		TargetNodeID: request.WorkerID,

		RuntimeID:       request.RuntimeID,
		CatalogSequence: request.CatalogSequence,

		CreatedAt: now,
		ExpiresAt: now.Add(runtimeJobTimeout),
	}

	_, err = tx.ExecContext(ctx, `
        INSERT INTO jobs (
            id, type, status, worker_id,
            target_node_id, created_at, expires_at,
            runtime_id, catalog_sequence
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
    `,
		job.ID,
		job.Type,
		job.Status,
		job.WorkerID,
		job.TargetNodeID,
		job.CreatedAt.Unix(),
		job.ExpiresAt.Unix(),
		job.RuntimeID,
		job.CatalogSequence,
	)

	if err != nil {
		apiError(w, 500, "job storage failed")
		return
	}

	if err := tx.Commit(); err != nil {
		apiError(w, 500, "storage error")
		return
	}

	w.Header().Set("Cache-Control", "no-store")

	respond(w, 201, job)
}
