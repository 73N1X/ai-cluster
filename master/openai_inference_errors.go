package main

import (
	"ai-cluster/protocol"
	"encoding/json"
	"errors"
)

var errOpenAIContextExceeded = errors.New(
	protocol.InferenceContextExceededError,
)

const openAIContextExceededMessage = "The request exceeds the available context window. " +
	"Reduce the input or conversation history."

func storedInferenceFailure(
	jobID string,
	payload string,
) error {

	fallback := errors.New("inference terminated")

	if len(payload) == 0 ||
		len(payload) > protocol.MaxInferenceResultJSONBytes {

		return fallback
	}

	var result protocol.JobResult

	if err := json.Unmarshal(
		[]byte(payload), &result,
	); err != nil {

		return fallback
	}

	if result.JobID != jobID ||
		result.Status != protocol.JobFailed ||
		result.Inference != nil {

		return fallback
	}

	switch result.Error {

	case protocol.InferenceContextExceededError:
		return errOpenAIContextExceeded

	default:
		return fallback
	}
}

func isOpenAIContextExceeded(err error) bool {
	return errors.Is(err, errOpenAIContextExceeded)
}

func openAIContextErrorPayload() map[string]any {

	return map[string]any{
		"error": map[string]any{
			"message": openAIContextExceededMessage,
			"type":    "invalid_request_error",
			"param":   "messages",
			"code":    protocol.InferenceContextExceededError,
		},
	}
}
