package main

import (
	"ai-cluster/protocol"
	"strings"
	"testing"
	"time"
)

func shardRemoteJobFixture(
	t *testing.T,
) protocol.Job {

	t.Helper()

	const gib uint64 = 1024 * 1024 * 1024

	devices := []protocol.InferenceShardDevice{
		{
			GPUUUID:    "GPU-11111111-1111-1111-1111-111111111111",
			ResourceID: "pci/0000:01:00.0",
			TotalBytes: 8 * gib,
			FreeBytes:  7 * gib,
		},
		{
			GPUUUID:    "GPU-22222222-2222-2222-2222-222222222222",
			ResourceID: "pci/0000:02:00.0",
			TotalBytes: 12 * gib,
			FreeBytes:  11 * gib,
		},
	}

	plan, err := protocol.PlanInferenceLayerSharding(
		12*gib, 1024, devices,
	)

	if err != nil {
		t.Fatal(err)
	}

	node := strings.Repeat("a", 32)

	now := time.Now().UTC()

	return protocol.Job{
		ID:     strings.Repeat("1", 64),
		Type:   protocol.JobInference,
		Status: protocol.JobDispatched,

		WorkerID:     node,
		TargetNodeID: node,

		GPUResourceID: devices[0].ResourceID,

		ModelID:         "test-model",
		CatalogSequence: 1,

		CreatedAt: now,
		ExpiresAt: now.Add(12 * time.Minute),

		Inference: &protocol.InferenceRequest{
			Backend:   "CUDA",
			RuntimeID: "llama-b12674-cuda12.4-win-amd64",

			Prompt:        "Test distributed inference",
			ContextTokens: 1024,
			MaxTokens:     128,
			Temperature:   0,

			ShardGPUUUIDs: []string{
				devices[0].GPUUUID,
				devices[1].GPUUUID,
			},

			ShardPlan: plan,
		},
	}
}

func TestShardedRemoteJobValidation(t *testing.T) {

	job := shardRemoteJobFixture(t)

	if !validShardedInferenceAssignment(job) {
		t.Fatal("Valid shard assignment rejected")
	}

	if !validRemoteJob(job, job.WorkerID) {
		t.Fatal("Valid remote shard job rejected")
	}

	t.Run("missing authorized plan", func(t *testing.T) {

		invalid := shardRemoteJobFixture(t)

		invalid.Inference.ShardPlan = nil

		if validRemoteJob(invalid, invalid.WorkerID) {
			t.Fatal("Unauthorized shard job accepted")
		}
	})

	t.Run("invalid primary reservation", func(t *testing.T) {

		invalid := shardRemoteJobFixture(t)

		invalid.GPUResourceID = "pci/0000:03:00.0"

		if validRemoteJob(invalid, invalid.WorkerID) {
			t.Fatal("Incorrect physical reservation accepted")
		}
	})

	t.Run("duplicate GPU", func(t *testing.T) {

		invalid := shardRemoteJobFixture(t)

		invalid.Inference.ShardGPUUUIDs[1] =
			invalid.Inference.ShardGPUUUIDs[0]

		if validRemoteJob(invalid, invalid.WorkerID) {
			t.Fatal("Duplicate shard device accepted")
		}
	})

	t.Run("expired job", func(t *testing.T) {

		invalid := shardRemoteJobFixture(t)

		invalid.ExpiresAt = time.Now().Add(-time.Second)

		if validRemoteJob(invalid, invalid.WorkerID) {
			t.Fatal("Expired shard job accepted")
		}
	})
}

func TestShardedRemoteJobExclusivity(t *testing.T) {

	var reservations remoteJobReservations

	sharded := shardRemoteJobFixture(t)

	single := sharded

	single.ID = strings.Repeat("2", 64)
	single.GPUResourceID = "pci/0000:03:00.0"

	single.Inference = &protocol.InferenceRequest{
		GPUUUID:       "GPU-33333333-3333-3333-3333-333333333333",
		Prompt:        "Independent inference",
		ContextTokens: 1024,
		MaxTokens:     128,
	}

	if !reservations.Acquire(single) {
		t.Fatal("Independent GPU reservation rejected")
	}

	if reservations.Acquire(sharded) {
		t.Fatal("Sharding accepted during individual execution")
	}

	reservations.Release(single.ID)

	if !reservations.Acquire(sharded) {
		t.Fatal("Exclusive shard reservation rejected")
	}

	if reservations.Acquire(single) {
		t.Fatal("Individual inference accepted during sharding")
	}

	if reservations.Acquire(sharded) {
		t.Fatal("Duplicate shard delivery accepted")
	}

	second := shardRemoteJobFixture(t)

	second.ID = strings.Repeat("3", 64)

	if reservations.Acquire(second) {
		t.Fatal("Concurrent sharded execution accepted")
	}

	if reservations.Active() != 1 {
		t.Fatal("Incorrect active reservation count")
	}

	reservations.Release(sharded.ID)

	if !reservations.Acquire(single) {
		t.Fatal("Individual execution blocked after release")
	}

	reservations.Release(single.ID)

	if reservations.Active() != 0 {
		t.Fatal("Local reservation leaked")
	}
}
