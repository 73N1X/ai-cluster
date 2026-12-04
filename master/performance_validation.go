package main

import (
	"ai-cluster/protocol"
	"fmt"
	"strings"
)

func validatePerformanceResult(
	job *protocol.Job,
	output *protocol.InferenceResult,
) error {

	request := job.Inference

	if request == nil ||
		request.BenchmarkProfile == "" {
		return nil
	}

	if !protocol.ValidPerformanceBenchmark(request) {
		return fmt.Errorf("invalid benchmark configuration")
	}

	if output == nil ||
		!strings.EqualFold(
			output.GPUUUID,
			request.GPUUUID,
		) ||
		output.RuntimeID != request.BenchmarkRuntimeID ||
		output.ModelCatalogSequence != job.CatalogSequence {

		return fmt.Errorf("benchmark resource identity mismatch")
	}

	if output.EngineReused {
		return fmt.Errorf(
			"cold benchmark cannot reuse a resident engine",
		)
	}

	var modelBufferBytes uint64

	switch request.Backend {

	case "Vulkan":

		if output.Backend != "Vulkan" ||
			output.VulkanAPIVersion != uint32(request.BenchmarkDriverAPI) ||
			!strings.EqualFold(
				output.VulkanDriverUUID,
				request.BenchmarkVulkanDriverUUID,
			) ||
			output.VulkanDriverVersion != request.BenchmarkVulkanDriverVersion {

			return fmt.Errorf("benchmark Vulkan driver mismatch")
		}

		modelBufferBytes = output.VulkanModelBufferBytes

	case "":

		if (output.Backend != "" && output.Backend != "CUDA") ||
			output.CUDADriverAPI != request.BenchmarkDriverAPI {

			return fmt.Errorf("benchmark CUDA driver mismatch")
		}

		modelBufferBytes = output.CUDAModelBufferBytes

	default:
		return fmt.Errorf("unsupported benchmark backend")
	}

	if modelBufferBytes == 0 ||
		output.PromptTokensPerSecond <= 0 ||
		output.TokensPerSecond <= 0 ||
		output.GenerationMS <= 0 {

		return fmt.Errorf("incomplete performance measurements")
	}

	return nil
}
