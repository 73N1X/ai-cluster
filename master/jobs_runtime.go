package main

import (
	"ai-cluster/protocol"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

const authorizedRuntimeID = "llama-b12674-cuda13.5-win-amd64"

const authorizedRuntimeCatalogSequence uint64 = 1

const runtimeMinimumDriverAPI = 13050

const runtimeMinimumDiskBytes uint64 = 2026232829

const runtimeJobTimeout = 2 * time.Hour

func runtimeNodeReady(node *protocol.Node) bool {
	if node == nil ||
		time.Since(node.LastSeen) > NodeTimeout ||
		node.Capabilities == nil ||
		!node.Capabilities.RuntimeProvision ||
		node.Network == nil ||
		!node.Network.Connected ||
		!validNetworkAddress(node.Network.Address) ||
		node.OS != "windows" ||
		node.Arch != "amd64" {
		return false
	}

	compute := node.Compute

	if compute == nil ||
		!compute.CUDAInitialized ||
		compute.MeasuredAt.IsZero() ||
		time.Since(compute.MeasuredAt) > 10*time.Minute ||
		compute.MeasuredAt.After(
			time.Now().Add(5*time.Minute),
		) ||
		compute.CUDADriverAPI < runtimeMinimumDriverAPI ||
		compute.DiskFreeBytes < runtimeMinimumDiskBytes ||
		compute.DiskFreeBytes > compute.DiskTotalBytes {
		return false
	}

	for _, device := range compute.CUDADevices {
		if device.ComputeMajor >= 8 {
			return true
		}
	}

	return false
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

	if request.RuntimeID != authorizedRuntimeID ||
		request.CatalogSequence != authorizedRuntimeCatalogSequence {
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

	if err != nil || !runtimeNodeReady(worker) {
		apiError(w, 409, "worker not eligible for runtime")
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
