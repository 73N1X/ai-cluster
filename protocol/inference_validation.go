package protocol

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

func ValidateInferenceRequest(
	request *InferenceRequest,
) error {
	if request == nil {
		return fmt.Errorf("missing inference request")
	}

	if !utf8.ValidString(request.Prompt) ||
		strings.TrimSpace(request.Prompt) == "" ||
		len(request.Prompt) > MaxInferencePromptBytes {
		return fmt.Errorf("invalid inference prompt")
	}

	if request.ContextTokens < MinInferenceContext ||
		request.ContextTokens > MaxInferenceContext {
		return fmt.Errorf("invalid inference context")
	}

	if request.MaxTokens <= 0 ||
		request.MaxTokens > MaxInferenceTokens ||
		request.MaxTokens >= request.ContextTokens {
		return fmt.Errorf("invalid generation token limit")
	}

	if math.IsNaN(request.Temperature) ||
		math.IsInf(request.Temperature, 0) ||
		request.Temperature < 0 ||
		request.Temperature > 2 {
		return fmt.Errorf("invalid sampling temperature")
	}

	if request.GPUUUID != "" &&
		!ValidInferenceGPUUUID(request.GPUUUID) {
		return fmt.Errorf("invalid inference GPU UUID")
	}

	if err := ValidateInferenceShardingRequest(request); err != nil {
		return err
	}

	if err := validateInferenceBackend(request); err != nil {
		return err
	}

	if !ValidPerformanceBenchmark(request) {
		return fmt.Errorf("invalid performance benchmark")
	}

	return nil

}
