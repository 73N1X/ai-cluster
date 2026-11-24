package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestMultiGPUAutomaticInferenceLifecycle(t *testing.T) {

	setupJobTest(t)
	setupRuntimeTestCatalog(t)
	setupModelTestCatalog(t)

	t.Setenv("CLUSTER_INFERENCE_JOBS", "1")
	t.Setenv("CLUSTER_AUTO_INFERENCE", "1")
	t.Setenv("CLUSTER_MULTI_GPU_EXECUTION", "1")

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
	node.Capabilities.MultiGPUExecution = true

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

	const secondGPU = "GPU-22222222-2222-2222-2222-222222222222"

	secondHardware := node.GPUs[0]
	secondHardware.UUID = secondGPU
	secondHardware.Name = "RTX Test GPU 2"

	node.GPUs = append(
		node.GPUs, secondHardware,
	)

	secondDevice := node.Compute.CUDADevices[0]
	secondDevice.UUID = secondGPU
	secondDevice.Name = "RTX Test GPU 2"
	secondDevice.Index = 1
	secondDevice.PCIBusID = "0000:02:00.0"

	node.Compute.CUDADevices = append(
		node.Compute.CUDADevices,
		secondDevice,
	)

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

	ctx := context.Background()

	dispatch := func(expected *protocol.Job) {

		t.Helper()

		job, err := dispatchJob(
			ctx,
			node,
			hashSecret(credential),
		)

		if err != nil {
			t.Fatal(err)
		}

		if job == nil ||
			job.ID != expected.ID ||
			job.Status != protocol.JobDispatched ||
			job.GPUResourceID != expected.GPUResourceID ||
			job.Inference == nil {

			t.Fatalf("Incorrect dispatch: %+v", job)
		}

		response := jobTestRequest(
			t,
			submitJobResult,
			credential,
			protocol.JobResult{
				JobID:  job.ID,
				Status: protocol.JobRunning,
			},
		)

		if response.Code != 200 {
			t.Fatalf(
				"Running transition rejected: %d %s",
				response.Code,
				response.Body.String(),
			)
		}
	}

	finish := func(job *protocol.Job) {

		t.Helper()

		response := jobTestRequest(
			t,
			submitJobResult,
			credential,
			protocol.JobResult{
				JobID:  job.ID,
				Status: protocol.JobFailed,
				Error:  "Synthetic execution finished",
			},
		)

		if response.Code != 200 {
			t.Fatalf(
				"Terminal transition rejected: %d %s",
				response.Code,
				response.Body.String(),
			)
		}
	}

	// Feature disabled: preserve legacy exclusivity.

	t.Setenv("CLUSTER_MULTI_GPU_EXECUTION", "0")

	legacy := submit(201)

	if legacy.GPUResourceID != "" {
		t.Fatal("Disabled feature created GPU reservation")
	}

	submit(409)

	dispatch(legacy)
	finish(legacy)

	// Older Worker: preserve legacy exclusivity.

	t.Setenv("CLUSTER_MULTI_GPU_EXECUTION", "1")

	node.Capabilities.MultiGPUExecution = false
	persist()

	legacy = submit(201)

	if legacy.GPUResourceID != "" {
		t.Fatal("Legacy Worker received GPU reservation")
	}

	submit(409)

	dispatch(legacy)
	finish(legacy)

	// Enable individual reservations.

	node.Capabilities.MultiGPUExecution = true
	persist()

	first := submit(201)

	if first.GPUResourceID == "" {
		t.Fatal("Missing first physical reservation")
	}

	dispatch(first)

	// First GPU is running. Second remains available.

	second := submit(201)

	if second.GPUResourceID == "" ||
		second.GPUResourceID == first.GPUResourceID {

		t.Fatal("Second job did not receive independent GPU")
	}

	dispatch(second)

	var running int

	if err := db.QueryRow(`
        SELECT COUNT(*)
        FROM jobs
        WHERE worker_id = ?
        AND status = 'running'
    `, workerID).Scan(&running); err != nil {

		t.Fatal(err)
	}

	if running != 2 {
		t.Fatalf(
			"Expected two concurrent running jobs, got %d",
			running,
		)
	}

	// Both GPUs occupied.

	submit(409)

	// A manual global reservation must also be rejected.

	body["worker_id"] = workerID
	submit(409)
	body["worker_id"] = "auto"

	// Release one resource while the other remains running.

	finish(first)

	third := submit(201)

	if third.GPUResourceID != first.GPUResourceID {
		t.Fatal("Released GPU was not reassigned")
	}

	dispatch(third)

	submit(409)

	finish(second)
	finish(third)

	t.Log("Legacy compatibility verified")
	t.Log("Feature flag verified")
	t.Log("Independent GPU assignments verified")
	t.Log("Concurrent dispatch verified")
	t.Log("Two simultaneous running jobs verified")
	t.Log("Resource exhaustion verified")
	t.Log("Individual GPU release and reassignment verified")
}
