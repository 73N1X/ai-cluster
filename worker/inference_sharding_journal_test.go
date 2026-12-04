package main

import (
	"ai-cluster/protocol"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestMaximumShardedInferenceJournal(t *testing.T) {

	job := shardRemoteJobFixture(t)

	const gib uint64 = 1024 * 1024 * 1024

	var devices []protocol.InferenceShardDevice
	var uuids []string

	for i := 0; i < protocol.MaxInferenceShardDevices; i++ {

		uuid := fmt.Sprintf(
			"GPU-11111111-1111-1111-1111-%012x",
			i+1,
		)

		devices = append(
			devices,
			protocol.InferenceShardDevice{
				GPUUUID: uuid,

				ResourceID: fmt.Sprintf(
					"pci/0000:%02x:00.0", i+1,
				),

				TotalBytes: 16 * gib,
				FreeBytes:  14 * gib,
			},
		)

		uuids = append(uuids, uuid)
	}

	plan, err := protocol.PlanInferenceLayerSharding(
		80*gib, 8192, devices,
	)

	if err != nil {
		t.Fatal(err)
	}

	job.Inference.ContextTokens = 8192
	job.Inference.MaxTokens = 512
	job.Inference.ShardGPUUUIDs = uuids
	job.Inference.ShardPlan = plan

	job.Inference.Prompt = strings.Repeat(
		"<", protocol.MaxInferencePromptBytes,
	)

	job.GPUResourceID = plan.Allocations[0].ResourceID

	if !validShardedInferenceAssignment(job) {
		t.Fatal("Invalid maximum sharded assignment")
	}

	output := &protocol.InferenceResult{
		Backend:              "CUDA",
		ModelID:              job.ModelID,
		RuntimeID:            job.Inference.RuntimeID,
		ModelCatalogSequence: job.CatalogSequence,

		Text: strings.Repeat(
			">", protocol.MaxInferenceOutputBytes,
		),

		ContextTokens:   8192,
		PromptTokens:    2048,
		GeneratedTokens: 512,

		ShardPlan:          plan,
		VRAMEstimatedBytes: plan.TotalRequiredBytes,
	}

	for i, device := range devices {

		allocation := plan.Allocations[i]

		measurement := protocol.InferenceShardMeasurement{
			GPUUUID:     device.GPUUUID,
			ResourceID:  device.ResourceID,
			DeviceIndex: i,
			Layers:      10,

			TotalBytes:      device.TotalBytes,
			FreeBeforeBytes: device.FreeBytes,

			ModelBufferBytes:   allocation.WeightBytes,
			KVBufferBytes:      128 * 1024 * 1024,
			ComputeBufferBytes: 256 * 1024 * 1024,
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

	result := &protocol.JobResult{
		JobID:     job.ID,
		Status:    protocol.JobCompleted,
		Inference: output,
	}

	encoded, err := json.Marshal(result)

	if err != nil {
		t.Fatal(err)
	}

	if len(encoded) > protocol.MaxInferenceResultJSONBytes {
		t.Fatal("Sharded result exceeds HTTP limit")
	}

	journal := jobJournal{
		Job:    job,
		Result: result,
	}

	data, err := json.Marshal(journal)

	if err != nil {
		t.Fatal(err)
	}

	if len(data) > maxJobJournalBytes {
		t.Fatal("Sharded journal exceeds storage limit")
	}

	dir := t.TempDir()

	if err := saveJobJournal(dir, journal); err != nil {
		t.Fatal(err)
	}

	loaded, err := loadJobJournal(dir, job.ID)

	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(loaded, &journal) {
		t.Fatal("Sharded journal recovery mismatch")
	}

	t.Logf(
		"Eight GPU result: %d / 524288 bytes",
		len(encoded),
	)

	t.Logf(
		"Eight GPU journal: %d / %d bytes",
		len(data), maxJobJournalBytes,
	)
}
