package main

import (
	"ai-cluster/protocol"
	"fmt"
	"regexp"
	"strings"
)

const maxInferenceGPUBytes uint64 = 16 * 1024 * 1024 * 1024 * 1024

var inferenceVulkanDriverUUIDPattern = regexp.MustCompile(
	`(?i)^[0-9a-f]{32}$`,
)

func validateVulkanInferenceResult(
	job *protocol.Job,
	output *protocol.InferenceResult,
) error {

	request := job.Inference

	if output.EngineReused &&
		(output.StartupMS != 0 || output.EngineAgeMS <= 0) {

		return fmt.Errorf(
			"invalid reused Vulkan engine timing",
		)
	}

	if request.Backend != "Vulkan" ||
		output.Backend != "Vulkan" ||
		request.RuntimeID != output.RuntimeID ||
		!strings.EqualFold(request.GPUUUID, output.GPUUUID) ||
		!protocol.ValidInferenceGPUUUID(output.GPUUUID) {

		return fmt.Errorf(
			"Vulkan inference assignment mismatch",
		)
	}

	distribution := masterRuntimeDistribution(
		output.RuntimeID,
	)

	if distribution == nil ||
		distribution.Backend != "Vulkan" {

		return fmt.Errorf(
			"unauthorized Vulkan runtime",
		)
	}

	if output.VulkanAPIVersion>>29 != 0 ||
		output.VulkanAPIVersion < protocol.VulkanAPIVersion12 ||
		output.VulkanAPIVersion < distribution.MinVulkanAPIVersion {

		return fmt.Errorf(
			"invalid Vulkan API version",
		)
	}

	if !inferenceVulkanDriverUUIDPattern.MatchString(
		output.VulkanDriverUUID,
	) || output.VulkanDriverUUID ==
		"00000000000000000000000000000000" {

		return fmt.Errorf(
			"invalid Vulkan driver UUID",
		)
	}

	if output.CUDADriverAPI != 0 ||
		output.CUDAModelBufferBytes != 0 ||
		output.CUDAKVBufferBytes != 0 ||
		output.CUDAComputeBufferBytes != 0 {

		return fmt.Errorf(
			"unexpected CUDA measurements in Vulkan result",
		)
	}

	capacity := output.VRAMTotalBytes

	if capacity == 0 ||
		capacity > maxInferenceGPUBytes ||
		output.VRAMFreeBeforeBytes > capacity ||
		output.VRAMEstimatedBytes == 0 ||
		output.VRAMEstimatedBytes > output.VRAMFreeBeforeBytes {

		return fmt.Errorf(
			"invalid Vulkan memory accounting",
		)
	}

	if output.VulkanModelBufferBytes == 0 ||
		output.VulkanModelBufferBytes > capacity ||
		output.VulkanKVBufferBytes > capacity ||
		output.VulkanComputeBufferBytes > capacity {

		return fmt.Errorf(
			"invalid Vulkan buffer measurements",
		)
	}

	allocated := output.VulkanModelBufferBytes +
		output.VulkanKVBufferBytes +
		output.VulkanComputeBufferBytes

	if allocated > capacity {
		return fmt.Errorf(
			"Vulkan allocations exceed device capacity",
		)
	}

	if output.ModelCatalogSequence == 0 ||
		output.ModelCatalogSequence != job.CatalogSequence {

		return fmt.Errorf(
			"Vulkan model catalog mismatch",
		)
	}

	if request.BenchmarkProfile != "" {
		return fmt.Errorf(
			"Vulkan benchmarks not enabled yet",
		)
	}

	return nil
}
