package protocol

import "fmt"

// Initial distributed chat support.
// Streaming and tool calls require separate transport
// and lifecycle validation before they can be admitted.
func ValidateDistributedChatRequest(
	request *InferenceRequest,
	chatEnabled bool,
) error {

	if err := ValidateInferenceRequest(request); err != nil {
		return err
	}

	if request.Stream ||
		UsesInferenceTools(request) ||
		request.Backend != "" ||
		request.RuntimeID != "" ||
		request.GPUUUID != "" ||
		request.BenchmarkProfile != "" ||
		request.ShardPlan != nil ||
		len(request.ShardGPUUUIDs) != 0 {

		return fmt.Errorf(
			"unsupported distributed inference options",
		)
	}

	if !chatEnabled {

		if !LegacyInferenceLimits(request) ||
			len(request.Messages) != 0 {

			return fmt.Errorf(
				"distributed chat capability required",
			)
		}

		return nil
	}

	if len(request.Messages) == 0 {

		return fmt.Errorf(
			"distributed chat requires messages",
		)
	}

	if request.ContextTokens > LegacyInferenceContext ||
		request.MaxTokens > LegacyInferenceTokens {

		return fmt.Errorf(
			"distributed chat exceeds experimental limits",
		)
	}

	if InferenceInputBytes(request) > 16384 {

		return fmt.Errorf(
			"distributed chat exceeds input byte limit",
		)
	}

	return nil
}
