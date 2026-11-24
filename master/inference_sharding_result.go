package main

import (
	"ai-cluster/protocol"
	"fmt"
	"reflect"
)

func validateShardedInferenceResult(
	job *protocol.Job,
	output *protocol.InferenceResult,
) error {

	if job == nil ||
		job.Inference == nil ||
		job.Inference.ShardPlan == nil ||
		output == nil ||
		output.ShardPlan == nil {

		return fmt.Errorf(
			"missing sharded inference result",
		)
	}

	plan := job.Inference.ShardPlan

	if err := protocol.ValidateInferenceShardPlan(
		plan,
	); err != nil {
		return err
	}

	if !reflect.DeepEqual(
		plan,
		output.ShardPlan,
	) {

		return fmt.Errorf(
			"sharded result differs from authorized plan",
		)
	}

	if output.Backend != "CUDA" ||
		output.GPUUUID != "" ||
		output.RuntimeID != job.Inference.RuntimeID ||
		output.EngineReused ||
		output.StartupMS <= 0 ||
		output.EngineAgeMS < output.StartupMS {

		return fmt.Errorf(
			"invalid sharded engine identity",
		)
	}

	if output.CUDADriverAPI <= 0 ||
		output.CUDADriverAPI > 100000 ||
		output.ModelCatalogSequence == 0 ||
		output.ModelCatalogSequence !=
			job.CatalogSequence {

		return fmt.Errorf(
			"invalid sharded runtime identity",
		)
	}

	if output.VulkanAPIVersion != 0 ||
		output.VulkanDriverVersion != 0 ||
		output.VulkanDriverUUID != "" ||
		output.VulkanModelBufferBytes != 0 ||
		output.VulkanKVBufferBytes != 0 ||
		output.VulkanComputeBufferBytes != 0 {

		return fmt.Errorf(
			"unexpected Vulkan sharding measurements",
		)
	}

	if err := protocol.ValidateInferenceShardMeasurements(
		plan,
		output.ShardMeasurements,
	); err != nil {
		return err
	}

	var total uint64
	var free uint64
	var model uint64
	var kv uint64
	var compute uint64

	for i, measurement := range output.ShardMeasurements {

		if measurement.FreeBeforeBytes <
			plan.Allocations[i].RequiredBytes ||
			measurement.KVBufferBytes == 0 ||
			measurement.ComputeBufferBytes == 0 {

			return fmt.Errorf(
				"incomplete shard memory accounting",
			)
		}

		total += measurement.TotalBytes
		free += measurement.FreeBeforeBytes
		model += measurement.ModelBufferBytes
		kv += measurement.KVBufferBytes
		compute += measurement.ComputeBufferBytes
	}

	if output.VRAMTotalBytes != total ||
		output.VRAMFreeBeforeBytes != free ||
		output.VRAMEstimatedBytes !=
			plan.TotalRequiredBytes ||
		output.CUDAModelBufferBytes != model ||
		output.CUDAKVBufferBytes != kv ||
		output.CUDAComputeBufferBytes != compute {

		return fmt.Errorf(
			"inconsistent aggregated shard measurements",
		)
	}

	return nil
}
