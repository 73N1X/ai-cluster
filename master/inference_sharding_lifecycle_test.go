package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestLocalModelShardingLifecycle(t *testing.T) {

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

	node.Capabilities.LocalModelSharding = true
	persist()

	ctx := context.Background()

	request := protocol.InferenceRequest{
		Backend:       "CUDA",
		RuntimeID:     runtimeID,
		Prompt:        "Write a Go function.",
		ContextTokens: 1024,
		MaxTokens:     128,
		Temperature:   0,

		ShardGPUUUIDs: []string{
			gpu, secondGPU,
		},
	}

	body := map[string]any{
		"worker_id": workerID,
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

	t.Log("Reject sharding with feature disabled")

	t.Setenv("CLUSTER_LOCAL_MODEL_SHARDING", "0")
	submit(503)

	t.Setenv("CLUSTER_LOCAL_MODEL_SHARDING", "1")

	t.Log("Reject unsupported Worker")

	node.Capabilities.LocalModelSharding = false
	persist()

	submit(409)

	node.Capabilities.LocalModelSharding = true
	persist()

	t.Log("Reject automatic explicit sharding")

	body["worker_id"] = "auto"
	submit(400)
	body["worker_id"] = workerID

	t.Log("Reject duplicate device identities")

	invalid := request

	invalid.ShardGPUUUIDs = []string{
		gpu, gpu,
	}

	body["inference"] = invalid
	submit(400)

	body["inference"] = request

	t.Log("Authorize sharded inference")

	created := submit(201)

	if created.GPUResourceID != "pci/0000:01:00.0" {
		t.Fatal("Invalid primary reservation")
	}

	if created.Inference != nil {
		t.Fatal("Inference request exposed in API response")
	}

	submit(409)

	t.Log("Reject individual jobs while group is reserved")

	single := protocol.InferenceRequest{
		GPUUUID:       gpu,
		Prompt:        "Independent inference",
		ContextTokens: 1024,
		MaxTokens:     128,
	}

	body["inference"] = single
	submit(409)

	body["worker_id"] = "auto"

	single.GPUUUID = ""
	body["inference"] = single

	submit(409)

	body["worker_id"] = workerID
	body["inference"] = request

	t.Log("Reject dispatch to older Worker")

	node.Capabilities.LocalModelSharding = false

	blocked, err := dispatchJob(
		ctx, node, hashSecret(credential),
	)

	if err != nil || blocked != nil {
		t.Fatalf(
			"Unsupported Worker received job: %v %v",
			blocked, err,
		)
	}

	node.Capabilities.LocalModelSharding = true

	t.Log("Dispatch authorized shard plan")

	job, err := dispatchJob(
		ctx, node, hashSecret(credential),
	)

	if err != nil {
		t.Fatal(err)
	}

	if job == nil ||
		job.ID != created.ID ||
		job.Inference == nil ||
		job.Inference.ShardPlan == nil {

		t.Fatal("Missing dispatched shard plan")
	}

	plan := job.Inference.ShardPlan

	if len(plan.Allocations) != 2 {
		t.Fatal("Invalid shard device count")
	}

	if err := protocol.ValidateInferenceShardPlan(
		plan,
	); err != nil {
		t.Fatal(err)
	}

	t.Log("Verify atomic physical reservations")

	var members int

	if err := db.QueryRow(`
        SELECT COUNT(*)
        FROM job_gpu_reservations
        WHERE job_id = ?
    `, job.ID).Scan(&members); err != nil {
		t.Fatal(err)
	}

	if members != 1 {
		t.Fatal("Missing secondary GPU reservation")
	}

	t.Log("Transition to running")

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

	output := protocol.InferenceResult{
		Backend:   "CUDA",
		ModelID:   model.ID,
		RuntimeID: runtimeID,

		ModelCatalogSequence: job.CatalogSequence,
		CUDADriverAPI:        13040,

		Text: "func add(a, b int) int { return a+b }",

		ContextTokens:   1024,
		PromptTokens:    32,
		GeneratedTokens: 24,

		StartupMS:    2000,
		EngineAgeMS:  3000,
		GenerationMS: 1000,
		DurationMS:   3500,

		TokensPerSecond:       24,
		PromptTokensPerSecond: 200,
		FinishReason:          "stop",

		ShardPlan:          plan,
		VRAMEstimatedBytes: plan.TotalRequiredBytes,
	}

	for i, allocation := range plan.Allocations {

		measurement := protocol.InferenceShardMeasurement{
			GPUUUID:    allocation.GPUUUID,
			ResourceID: allocation.ResourceID,

			DeviceIndex: i,
			Layers:      16,

			TotalBytes:      16 * gib,
			FreeBeforeBytes: 15000 * 1024 * 1024,

			ModelBufferBytes:   allocation.WeightBytes,
			KVBufferBytes:      16 * 1024 * 1024,
			ComputeBufferBytes: 32 * 1024 * 1024,
		}

		output.ShardMeasurements = append(
			output.ShardMeasurements,
			measurement,
		)

		output.VRAMTotalBytes += measurement.TotalBytes

		output.VRAMFreeBeforeBytes +=
			measurement.FreeBeforeBytes

		output.CUDAModelBufferBytes +=
			measurement.ModelBufferBytes

		output.CUDAKVBufferBytes +=
			measurement.KVBufferBytes

		output.CUDAComputeBufferBytes +=
			measurement.ComputeBufferBytes
	}

	report := func(
		inference protocol.InferenceResult,
		expected int,
	) {

		t.Helper()

		response := jobTestRequest(
			t, submitJobResult, credential,
			protocol.JobResult{
				JobID:     job.ID,
				Status:    protocol.JobCompleted,
				Inference: &inference,
			},
		)

		if response.Code != expected {
			t.Fatalf(
				"Expected result HTTP %d, got %d: %s",
				expected,
				response.Code,
				response.Body.String(),
			)
		}
	}

	t.Log("Reject inconsistent aggregated memory")

	modified := output
	modified.CUDAModelBufferBytes++

	report(modified, 400)

	t.Log("Reject incomplete GPU measurements")

	modified = output

	modified.ShardMeasurements =
		modified.ShardMeasurements[:1]

	report(modified, 400)

	t.Log("Reject unauthorized physical device")

	modified = output

	modified.ShardMeasurements = append(
		[]protocol.InferenceShardMeasurement(nil),
		output.ShardMeasurements...,
	)

	modified.ShardMeasurements[1].ResourceID =
		"pci/0000:03:00.0"

	report(modified, 400)

	t.Log("Reject modified shard plan")

	modified = output

	modifiedPlan := *plan
	modifiedPlan.ModelBytes++

	modified.ShardPlan = &modifiedPlan

	report(modified, 400)

	t.Log("Accept valid sharded result")

	report(output, 200)

	t.Log("Verify idempotent result submission")

	report(output, 200)

	t.Log("Verify resource release")

	tx, err := db.BeginTx(ctx, nil)

	if err != nil {
		t.Fatal(err)
	}

	defer tx.Rollback()

	for _, allocation := range plan.Allocations {

		available, err := gpuReservationAvailable(
			ctx,
			tx,
			workerID,
			allocation.ResourceID,
		)

		if err != nil || !available {
			t.Fatalf(
				"GPU reservation not released: %s %v",
				allocation.ResourceID, err,
			)
		}
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	t.Log("Reject client-authorized shard plan")

	invalid = request
	invalid.ShardPlan = plan

	body["inference"] = invalid

	submit(400)

	t.Log("Local model sharding lifecycle verified")
}
