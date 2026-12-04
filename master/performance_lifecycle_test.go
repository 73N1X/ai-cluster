package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAutomaticPerformanceLifecycle(t *testing.T) {
	setupJobTest(t)
	setupRuntimeTestCatalog(t)
	setupModelTestCatalog(t)

	masterModelCatalog.Models[0].ContextTokens = 32768

	model := masterModelCatalog.Models[0]

	t.Setenv("CLUSTER_AUTO_PERFORMANCE", "1")
	t.Setenv("CLUSTER_INFERENCE_JOBS", "1")
	t.Setenv("CLUSTER_AUTO_MODEL", model.ID)

	ctx := context.Background()

	const (
		gpuA      = "GPU-11111111-1111-1111-1111-111111111111"
		gpuB      = "GPU-22222222-2222-2222-2222-222222222222"
		runtimeID = "llama-b12674-cuda12.4-win-amd64"
		mib       = 1024 * 1024
	)

	id := strings.Repeat("a", 32)
	credential := strings.Repeat("b", 64)

	node := insertJobTestNode(
		t, id, credential, "100.64.0.10",
	)

	node.OS = "windows"
	node.Arch = "amd64"

	node.Capabilities.RuntimeProvision = true
	node.Capabilities.ModelProvision = true
	node.Capabilities.InferenceExecution = true
	node.Capabilities.GPUSelection = true

	now := time.Now().UTC()

	node.Compute = &protocol.ComputeTelemetry{
		CUDAInitialized: true,
		CUDADriverAPI:   13040,
		MeasuredAt:      now,

		RuntimeReady:      true,
		RuntimeID:         runtimeID,
		RuntimeVersion:    "b12674",
		RuntimeMeasuredAt: &now,

		DiskFreeBytes:  100 * 1024 * 1024 * 1024,
		DiskTotalBytes: 200 * 1024 * 1024 * 1024,

		CUDADevices: []protocol.CUDADevice{
			{
				Index:        0,
				UUID:         gpuA,
				Name:         "Device A",
				ComputeMajor: 8,
				ComputeMinor: 9,
				MemoryBytes:  8192 * mib,
			},
			{
				Index:        1,
				UUID:         gpuB,
				Name:         "Device B",
				ComputeMajor: 8,
				ComputeMinor: 6,
				MemoryBytes:  12288 * mib,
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

	node.GPUs = []protocol.GPU{
		{
			Name:        "Device A",
			UUID:        gpuA,
			Backend:     "CUDA",
			VRAMTotalMB: 8192,
			VRAMFreeMB:  7000,
		},
		{
			Name:        "Device B",
			UUID:        gpuB,
			Backend:     "CUDA",
			VRAMTotalMB: 12288,
			VRAMFreeMB:  11000,
		},
	}

	persist := func(seen time.Time) {
		t.Helper()

		payload, err := json.Marshal(node)

		if err != nil {
			t.Fatal(err)
		}

		_, err = db.Exec(`
            UPDATE nodes
            SET payload = ?, last_seen = ?
            WHERE id = ?
        `, string(payload), seen.Unix(), id)

		if err != nil {
			t.Fatal(err)
		}
	}

	schedule := func() *protocol.Job {
		t.Helper()

		job, err := schedulePerformanceBenchmark(ctx, id)

		if err != nil {
			t.Fatal(err)
		}

		return job
	}

	persist(now.Add(-time.Hour))

	if schedule() != nil {
		t.Fatal("Offline worker received benchmark")
	}

	node.Capabilities.GPUSelection = false
	persist(now)

	if schedule() != nil {
		t.Fatal("Legacy worker received benchmark")
	}

	node.Capabilities.GPUSelection = true
	persist(now)

	first := schedule()

	if first == nil ||
		first.Inference == nil ||
		!strings.EqualFold(first.Inference.GPUUUID, gpuA) {
		t.Fatal("First GPU benchmark not scheduled")
	}

	if schedule() != nil {
		t.Fatal("Duplicate active benchmark scheduled")
	}

	node.LastSeen = now

	dispatched, err := dispatchJob(
		ctx, node, hashSecret(credential),
	)

	if err != nil || dispatched == nil ||
		dispatched.ID != first.ID {
		t.Fatal("Benchmark dispatch failed", err)
	}

	running := protocol.JobResult{
		JobID:  first.ID,
		Status: protocol.JobRunning,
	}

	response := jobTestRequest(
		t, submitJobResult, credential, running,
	)

	if response.Code != 200 {
		t.Fatal(response.Body.String())
	}

	result := protocol.JobResult{
		JobID:  first.ID,
		Status: protocol.JobCompleted,

		Inference: &protocol.InferenceResult{
			ModelID:              model.ID,
			RuntimeID:            runtimeID,
			GPUUUID:              gpuA,
			CUDADriverAPI:        13040,
			ModelCatalogSequence: masterModelCatalog.Sequence,

			Text: "Generated benchmark output",

			ContextTokens:   1024,
			PromptTokens:    70,
			GeneratedTokens: 256,

			StartupMS:    2000,
			GenerationMS: 3200,
			DurationMS:   7000,

			PromptTokensPerSecond: 1000,
			TokensPerSecond:       80,

			VRAMTotalBytes:      8192 * mib,
			VRAMFreeBeforeBytes: 7000 * mib,
			VRAMEstimatedBytes:  5500 * mib,

			CUDAModelBufferBytes:   4400 * mib,
			CUDAKVBufferBytes:      128 * mib,
			CUDAComputeBufferBytes: 256 * mib,

			FinishReason: "length",
		},
	}

	// Wrong GPU must not be accepted.
	result.Inference.GPUUUID = gpuB

	response = jobTestRequest(
		t, submitJobResult, credential, result,
	)

	if response.Code != 400 {
		t.Fatal("Wrong GPU result accepted")
	}

	result.Inference.GPUUUID = gpuA

	response = jobTestRequest(
		t, submitJobResult, credential, result,
	)

	if response.Code != 200 {
		t.Fatal("Benchmark completion rejected",
			response.Body.String())
	}

	response = jobTestRequest(
		t, submitJobResult, credential, result,
	)

	if response.Code != 200 {
		t.Fatal("Duplicate result rejected")
	}

	var count int
	var speed float64
	var storedGPU string

	err = db.QueryRow(`
        SELECT COUNT(*)
        FROM performance_profiles
    `).Scan(&count)

	if err != nil || count != 1 {
		t.Fatal("Profile count mismatch", count, err)
	}

	err = db.QueryRow(`
        SELECT gpu_uuid, tokens_per_second
        FROM performance_profiles
        WHERE worker_id = ?
    `, id).Scan(&storedGPU, &speed)

	if err != nil ||
		storedGPU != strings.ToLower(gpuA) ||
		speed != 80 {
		t.Fatal("Stored profile mismatch", err)
	}

	var backend string
	var driverAPI int

	err = db.QueryRow(`
        SELECT backend, driver_api, tokens_per_second
        FROM performance_profiles_v2
        WHERE worker_id = ?
        AND gpu_uuid = ?
    `, id, strings.ToLower(gpuA)).Scan(
		&backend, &driverAPI, &speed,
	)

	if err != nil ||
		backend != "CUDA" ||
		driverAPI != 13040 ||
		speed != 80 {

		t.Fatal("Generic CUDA profile mismatch", err)
	}

	// Remove only the V2 copy in the isolated test database.
	// Initialization must migrate the legacy profile again.
	if _, err := db.Exec(`
        DELETE FROM performance_profiles_v2
    `); err != nil {
		t.Fatal(err)
	}

	if err := initPerformanceStorageV2(); err != nil {
		t.Fatal("Legacy performance migration failed", err)
	}

	err = db.QueryRow(`
        SELECT COUNT(*)
        FROM performance_profiles_v2
    `).Scan(&count)

	if err != nil || count != 1 {
		t.Fatal("Migrated profile count mismatch", count, err)
	}

	if err := initPerformanceStorageV2(); err != nil {
		t.Fatal(err)
	}

	err = db.QueryRow(`
        SELECT COUNT(*)
        FROM performance_profiles_v2
    `).Scan(&count)

	if err != nil || count != 1 {
		t.Fatal("Migration is not idempotent", count, err)
	}

	t.Log("Generic CUDA storage verified")
	t.Log("Legacy CUDA migration verified")
	t.Log("Idempotent V2 initialization verified")

	// Storage initialization must preserve profiles.
	if err := initJobStorage(); err != nil {
		t.Fatal(err)
	}

	err = db.QueryRow(`
        SELECT COUNT(*)
        FROM performance_profiles
    `).Scan(&count)

	if err != nil || count != 1 {
		t.Fatal("Storage initialization lost profile")
	}

	second := schedule()

	if second == nil ||
		!strings.EqualFold(second.Inference.GPUUUID, gpuB) {
		t.Fatal("Second GPU not scheduled independently")
	}

	// Simulate a failed benchmark.
	_, err = db.Exec(`
        UPDATE jobs
        SET status = 'failed', finished_at = ?
        WHERE id = ?
    `, time.Now().Unix(), second.ID)

	if err != nil {
		t.Fatal(err)
	}

	if schedule() != nil {
		t.Fatal("Benchmark retry backoff ignored")
	}

	// Expire the first GPU profile.
	_, err = db.Exec(`
        UPDATE performance_profiles
        SET measured_at = ?
        WHERE worker_id = ?
    `,
		time.Now().Add(-25*time.Hour).Unix(),
		id,
	)

	if err != nil {
		t.Fatal(err)
	}

	// Move its previous completion outside retry delay.
	_, err = db.Exec(`
        UPDATE jobs SET finished_at = ?
        WHERE id = ?
    `,
		time.Now().Add(-25*time.Hour).Unix(),
		first.ID,
	)

	if err != nil {
		t.Fatal(err)
	}

	refresh := schedule()

	if refresh == nil ||
		!strings.EqualFold(refresh.Inference.GPUUUID, gpuA) {
		t.Fatal("Expired performance profile not refreshed")
	}

	t.Log("Offline worker exclusion verified")
	t.Log("Legacy worker exclusion verified")
	t.Log("Explicit GPU benchmark assignment verified")
	t.Log("Duplicate active job protection verified")
	t.Log("Benchmark result validation verified")
	t.Log("Transactional profile persistence verified")
	t.Log("Idempotent result submission verified")
	t.Log("Storage reinitialization verified")
	t.Log("Independent multi-GPU profiling verified")
	t.Log("Retry backoff verified")
	t.Log("Expired profile refresh verified")
}
