package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAutomaticModelShardingLifecycle(t *testing.T) {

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

	t.Setenv("CLUSTER_LOCAL_MODEL_SHARDING", "1")
	t.Setenv("CLUSTER_AUTO_MODEL_SHARDING", "1")

	node.Capabilities.LocalModelSharding = true

	request := protocol.InferenceRequest{
		Prompt:        "Write a Go function.",
		ContextTokens: 1024,
		MaxTokens:     128,
	}

	body := map[string]any{
		"worker_id": "auto",
		"model_id":  model.ID,
		"inference": request,
	}

	ctx := context.Background()

	submit := func(expected int) *protocol.Job {

		t.Helper()

		response := jobTestRequest(
			t, createInferenceJob, credential, body,
		)

		if response.Code != expected {

			t.Fatalf(
				"Expected HTTP %d, got %d: %s",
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

	dispatch := func(expected *protocol.Job) *protocol.Job {

		t.Helper()

		job, err := dispatchJob(
			ctx, node, hashSecret(credential),
		)

		if err != nil {
			t.Fatal(err)
		}

		if job == nil ||
			job.ID != expected.ID ||
			job.Inference == nil {

			t.Fatal("Unexpected automatic dispatch")
		}

		response := jobTestRequest(
			t, submitJobResult, credential,
			protocol.JobResult{
				JobID:  job.ID,
				Status: protocol.JobRunning,
			},
		)

		if response.Code != 200 {
			t.Fatal(response.Body.String())
		}

		return job
	}

	finish := func(job *protocol.Job) {

		t.Helper()

		response := jobTestRequest(
			t, submitJobResult, credential,
			protocol.JobResult{
				JobID:  job.ID,
				Status: protocol.JobFailed,
				Error:  "Synthetic execution finished",
			},
		)

		if response.Code != 200 {
			t.Fatal(response.Body.String())
		}
	}

	t.Log("Prefer an eligible single GPU")

	persist()

	single := dispatch(submit(201))

	if single.Inference.ShardPlan != nil ||
		len(single.Inference.ShardGPUUUIDs) != 0 {

		t.Fatal("Unnecessary sharding selected")
	}

	finish(single)

	t.Log("Reduce individual GPU capacity")

	const mib uint64 = 1024 * 1024

	overhead := uint64(768*1024*1024) +
		uint64(request.ContextTokens)*128*1024

	modelBytes := uint64(model.DownloadBytes)

	// Each GPU can hold roughly half the model plus
	// its own overhead, but not the complete model.
	freeMB := (modelBytes/2 + overhead + 64*mib) / mib

	if freeMB*mib >= modelBytes+overhead {
		t.Fatal("Model fixture too small for test")
	}

	for i := range node.GPUs {

		node.GPUs[i].VRAMFreeMB = freeMB
	}

	persist()

	t.Log("Reject fallback when automatic sharding disabled")

	t.Setenv("CLUSTER_AUTO_MODEL_SHARDING", "0")

	submit(409)

	t.Setenv("CLUSTER_AUTO_MODEL_SHARDING", "1")

	t.Log("Reject fallback when local sharding disabled")

	t.Setenv("CLUSTER_LOCAL_MODEL_SHARDING", "0")

	submit(409)

	t.Setenv("CLUSTER_LOCAL_MODEL_SHARDING", "1")

	t.Log("Reject unsupported Worker")

	node.Capabilities.LocalModelSharding = false
	persist()

	submit(409)

	node.Capabilities.LocalModelSharding = true
	persist()

	t.Log("Automatically select two GPU shards")

	sharded := dispatch(submit(201))

	if sharded.Inference.ShardPlan == nil ||
		len(sharded.Inference.ShardGPUUUIDs) != 2 ||
		sharded.Inference.Backend != "CUDA" {

		t.Fatal("Automatic shard assignment missing")
	}

	if err := protocol.ValidateInferenceShardPlan(
		sharded.Inference.ShardPlan,
	); err != nil {
		t.Fatal(err)
	}

	t.Log("Reject another job while group is running")

	submit(409)

	finish(sharded)

	t.Log("Automatically reuse released resources")

	second := dispatch(submit(201))

	if second.Inference.ShardPlan == nil {
		t.Fatal("Released shard group not reassigned")
	}

	finish(second)

	t.Log("Reject insufficient aggregate VRAM")

	for i := range node.GPUs {

		node.GPUs[i].VRAMFreeMB = 512
	}

	persist()

	submit(409)

	t.Log("Automatic sharding lifecycle verified")
}
