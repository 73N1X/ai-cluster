package main

import (
	"ai-cluster/protocol"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAutomaticInferenceLifecycle(t *testing.T) {

	setupJobTest(t)
	setupRuntimeTestCatalog(t)
	setupModelTestCatalog(t)

	t.Setenv("CLUSTER_INFERENCE_JOBS", "1")
	t.Setenv("CLUSTER_AUTO_INFERENCE", "1")
	t.Setenv("CLUSTER_VULKAN_INFERENCE_JOBS", "0")

	if masterModelCatalog.Models[0].ContextTokens == 0 {
		masterModelCatalog.Models[0].ContextTokens = 32768
	}

	model := masterModelCatalog.Models[0]

	const gib uint64 = 1024 * 1024 * 1024
	const gpu = "GPU-12345678-1234-1234-1234-123456789abc"
	const runtimeID = "llama-b12674-cuda12.4-win-amd64"

	workerID := strings.Repeat("a", 32)
	credential := strings.Repeat("b", 64)

	node := insertJobTestNode(
		t,
		workerID,
		credential,
		"100.64.0.10",
	)

	now := time.Now().UTC()

	node.OS = "windows"
	node.Arch = "amd64"

	node.Capabilities.RuntimeProvision = true
	node.Capabilities.ModelProvision = true
	node.Capabilities.InferenceExecution = true
	node.Capabilities.GPUSelection = true

	node.GPUs = []protocol.GPU{
		{
			UUID:        gpu,
			Name:        "RTX Test GPU",
			Vendor:      "NVIDIA",
			Backend:     "CUDA",
			VRAMTotalMB: 16384,
			VRAMFreeMB:  15000,
		},
	}

	node.Compute = &protocol.ComputeTelemetry{
		CUDAInitialized:   true,
		CUDADriverAPI:     13040,
		MeasuredAt:        now,
		RuntimeReady:      true,
		RuntimeID:         runtimeID,
		RuntimeVersion:    "b12674",
		RuntimeMeasuredAt: &now,
		DiskFreeBytes:     100 * gib,
		DiskTotalBytes:    200 * gib,

		CUDADevices: []protocol.CUDADevice{
			{
				Index:        0,
				UUID:         gpu,
				Name:         "RTX Test GPU",
				ComputeMajor: 8,
				ComputeMinor: 9,
				MemoryBytes:  16 * gib,
				PCIBusID:     "0000:01:00.0",
			},
		},

		Models: []protocol.InstalledModelTelemetry{
			{
				ModelID:         model.ID,
				Revision:        model.Revision,
				CatalogSequence: masterModelCatalog.Sequence,
				Installed:       true,
				Verified:        true,
				FilesVerified:   len(model.Files),
				TotalBytes:      model.DownloadBytes,
				MeasuredAt:      now,
			},
		},
	}

	persist := func() {

		t.Helper()

		payload, err := json.Marshal(node)

		if err != nil {
			t.Fatal(err)
		}

		_, err = db.Exec(
			"UPDATE nodes SET payload = ? WHERE id = ?",
			string(payload), workerID,
		)

		if err != nil {
			t.Fatal(err)
		}
	}

	persist()

	request := protocol.InferenceRequest{
		Prompt:        "Write a simple Go function.",
		ContextTokens: 1024,
		MaxTokens:     128,
		Temperature:   0,
	}

	body := map[string]any{
		"worker_id": "auto",
		"model_id":  model.ID,
		"inference": request,
	}

	submit := func(expected int) *protocol.Job {

		t.Helper()

		response := jobTestRequest(
			t, createInferenceJob, credential, body,
		)

		if response.Code != expected {
			t.Fatalf(
				"Expected HTTP %d, received %d: %s",
				expected,
				response.Code,
				response.Body.String(),
			)
		}

		if expected != 201 {
			return nil
		}

		var job protocol.Job

		if err := json.Unmarshal(
			response.Body.Bytes(), &job,
		); err != nil {
			t.Fatal(err)
		}

		return &job
	}

	// Automatic selection must respect its own feature flag.
	t.Setenv("CLUSTER_AUTO_INFERENCE", "0")
	submit(503)

	t.Setenv("CLUSTER_AUTO_INFERENCE", "1")

	// Automatic selection cannot override GPU assignment.
	explicit := request
	explicit.GPUUUID = gpu

	body["inference"] = explicit
	submit(400)
	body["inference"] = request

	// Initial model recovery must block scheduling.
	node.Compute.ModelRecoveryPending = true
	persist()
	submit(409)

	node.Compute.ModelRecoveryPending = false

	// Initial runtime recovery must also block scheduling.
	node.Compute.RuntimeRecoveryPending = true
	persist()
	submit(409)

	node.Compute.RuntimeRecoveryPending = false

	// Insufficient VRAM must block cold inference.
	node.GPUs[0].VRAMFreeMB = 128
	persist()
	submit(409)

	node.GPUs[0].VRAMFreeMB = 15000
	persist()

	// Offline workers cannot receive automatic jobs.
	_, err := db.Exec(
		"UPDATE nodes SET last_seen = ? WHERE id = ?",
		now.Add(-time.Hour).Unix(),
		workerID,
	)

	if err != nil {
		t.Fatal(err)
	}

	submit(409)

	_, err = db.Exec(
		"UPDATE nodes SET last_seen = ? WHERE id = ?",
		time.Now().Unix(),
		workerID,
	)

	if err != nil {
		t.Fatal(err)
	}

	// No performance profile: deterministic fallback.
	job := submit(201)

	if job.WorkerID != workerID ||
		job.TargetNodeID != workerID ||
		job.Status != protocol.JobQueued ||
		job.Inference != nil {

		t.Fatal("Invalid automatic job assignment")
	}

	var payload string

	err = db.QueryRow(
		"SELECT inference_request FROM jobs WHERE id = ?",
		job.ID,
	).Scan(&payload)

	if err != nil {
		t.Fatal(err)
	}

	var assigned protocol.InferenceRequest

	if err := json.Unmarshal(
		[]byte(payload), &assigned,
	); err != nil {
		t.Fatal(err)
	}

	if !strings.EqualFold(assigned.GPUUUID, gpu) ||
		assigned.Backend != "" ||
		assigned.RuntimeID != "" ||
		assigned.Prompt != request.Prompt {

		t.Fatal("Incorrect persisted CUDA assignment")
	}

	// Prevent additional assignments to the same worker.
	submit(409)

	// Manual inference must share the same reservation.
	body["worker_id"] = workerID
	submit(409)

	t.Log("Automatic API verified")
	t.Log("Recovery guards verified")
	t.Log("VRAM eligibility verified")
	t.Log("Offline exclusion verified")
	t.Log("Fallback assignment verified")
	t.Log("Atomic worker reservation verified")
}
