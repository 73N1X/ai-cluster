package main

import (
	"fmt"
	"regexp"
	"strings"
)

var inferenceVulkanModelPattern = regexp.MustCompile(
	`(?im)(?:^|[ \t])Vulkan0[ \t]+model buffer size[ \t]*=[ \t]*([0-9]+(?:\.[0-9]+)?)[ \t]*MiB`,
)

var inferenceVulkanKVPattern = regexp.MustCompile(
	`(?im)(?:^|[ \t])Vulkan0[ \t]+KV buffer size[ \t]*=[ \t]*([0-9]+(?:\.[0-9]+)?)[ \t]*MiB`,
)

var inferenceVulkanComputePattern = regexp.MustCompile(
	`(?im)(?:^|[ \t])Vulkan0[ \t]+compute buffer size[ \t]*=[ \t]*([0-9]+(?:\.[0-9]+)?)[ \t]*MiB`,
)

func measureBackendModelBuffer(
	output *inferenceOutputBuffer,
	backend string,
) (uint64, error) {

	switch backend {

	case "CUDA":
		return measureCUDAModelBuffer(output)

	case "Vulkan":

		text, _ := output.Snapshot()

		value, err := measureOptionalCUDABuffer(
			text,
			inferenceVulkanModelPattern,
		)

		if err != nil {
			return 0, err
		}

		if value == 0 {
			return 0, fmt.Errorf(
				"Vulkan model buffer measurement unavailable",
			)
		}

		return value, nil

	default:
		return 0, fmt.Errorf(
			"unsupported inference backend: %s", backend,
		)
	}
}

func measureBackendAdditionalBuffers(
	output *inferenceOutputBuffer,
	backend string,
) (uint64, uint64, error) {

	switch backend {

	case "CUDA":
		return measureAdditionalCUDABuffers(output)

	case "Vulkan":

		text, _ := output.Snapshot()

		kv, err := measureOptionalCUDABuffer(
			text,
			inferenceVulkanKVPattern,
		)

		if err != nil {
			return 0, 0, err
		}

		compute, err := measureOptionalCUDABuffer(
			text,
			inferenceVulkanComputePattern,
		)

		if err != nil {
			return 0, 0, err
		}

		return kv, compute, nil

	default:
		return 0, 0, fmt.Errorf(
			"unsupported inference backend: %s", backend,
		)
	}
}

func effectiveInferenceBackend(backend string) string {

	if strings.TrimSpace(backend) == "" {
		return "CUDA"
	}

	return backend
}
