package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestInferenceAdmissionRecentCompletion(t *testing.T) {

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

	ctx := context.Background()

	admission := inferenceAdmissionRequest{
		WorkerID:  "auto",
		ModelID:   model.ID,
		Inference: &request,
	}

	job, rejection := admitInferenceJobOnce(
		ctx, admission,
	)

	if rejection != nil || job == nil {
		t.Fatalf("initial admission failed: %+v", rejection)
	}

	// Neither GPU currently has enough free memory.
	for i := range node.GPUs {
		node.GPUs[i].VRAMFreeMB = 0
	}

	persist()

	check := func(expected bool) {
		t.Helper()

		next, rejection := admitInferenceJobOnce(
			ctx, admission,
		)

		if next != nil ||
			rejection == nil ||
			rejection.Status != 409 ||
			rejection.Message != inferenceNoEligibleWorker ||
			rejection.Retryable != expected {

			t.Fatalf(
				"unexpected admission: job=%+v rejection=%+v expected_retry=%t",
				next, rejection, expected,
			)
		}
	}

	// Active job: never classify as a completed transition.
	check(false)

	result := protocol.JobResult{
		JobID:  job.ID,
		Status: protocol.JobCompleted,
		Inference: &protocol.InferenceResult{
			ModelID:      model.ID,
			RuntimeID:    runtimeID,
			FinishReason: "stop",
		},
	}

	raw, err := json.Marshal(result)

	if err != nil {
		t.Fatal(err)
	}

	// Synthetic terminal state for testing scheduler classification.
	_, err = db.Exec(`
        UPDATE jobs
        SET status = 'completed',
            finished_at = ?,
            result = ?
        WHERE id = ?
    `, time.Now().Unix(), string(raw), job.ID)

	if err != nil {
		t.Fatal(err)
	}

	// Recent, compatible completed inference.
	check(true)

	// An incompatible context must not cause a retry.
	request.ContextTokens = 2048
	check(false)
	request.ContextTokens = 1024

	// Old completion must not cause a retry.
	_, err = db.Exec(`
        UPDATE jobs SET finished_at = ?
        WHERE id = ?
    `, time.Now().Add(-time.Minute).Unix(), job.ID)

	if err != nil {
		t.Fatal(err)
	}

	check(false)

	t.Log("Active resource exhaustion rejected immediately")
	t.Log("Recent compatible completion identified")
	t.Log("Different context rejected immediately")
	t.Log("Expired transition rejected immediately")
}
