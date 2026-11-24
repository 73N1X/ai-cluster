package protocol

import (
	"fmt"
	"regexp"
)

var inferenceRuntimeIDPattern = regexp.MustCompile(
	`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`,
)

func validateInferenceBackend(
	request *InferenceRequest,
) error {

	if len(request.ShardGPUUUIDs) != 0 {
		return ValidateInferenceShardingRequest(request)
	}

	switch request.Backend {

	case "":
		if request.RuntimeID != "" {
			return fmt.Errorf(
				"explicit runtime requires backend",
			)
		}

	case "CUDA", "Vulkan":

		if !inferenceRuntimeIDPattern.MatchString(
			request.RuntimeID,
		) {
			return fmt.Errorf(
				"invalid inference runtime ID",
			)
		}

		if !ValidInferenceGPUUUID(
			request.GPUUUID,
		) {
			return fmt.Errorf(
				"explicit backend requires GPU UUID",
			)
		}

		if request.BenchmarkProfile != "" &&
			request.Backend != "Vulkan" {
			return fmt.Errorf(
				"explicit backend benchmarks not supported yet",
			)
		}

	default:
		return fmt.Errorf(
			"unsupported inference backend",
		)
	}

	return nil
}
