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
		output.CUDADriverAPI != request.BenchmarkDriverAPI ||
		output.ModelCatalogSequence != job.CatalogSequence {

		return fmt.Errorf("benchmark resource identity mismatch")
	}

	if output.EngineReused {
		return fmt.Errorf(
			"cold benchmark cannot reuse a resident engine",
		)
	}

	if output.CUDAModelBufferBytes == 0 ||
		output.PromptTokensPerSecond <= 0 ||
		output.TokensPerSecond <= 0 ||
		output.GenerationMS <= 0 {

		return fmt.Errorf("incomplete performance measurements")
	}

	return nil
}
