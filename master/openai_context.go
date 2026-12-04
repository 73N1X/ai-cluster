package main

import "ai-cluster/protocol"

func openAIContextLimit(
	messages []protocol.InferenceMessage,
	maxTokens, maxCompletionTokens *int,
) int {

	outputTokens := 256

	if maxTokens != nil {
		outputTokens = *maxTokens
	}

	if maxCompletionTokens != nil {
		outputTokens = *maxCompletionTokens
	}

	inputBytes := 0

	for _, message := range messages {
		inputBytes += len(message.Content) +
			len(message.Role)
	}

	// Conservative heuristic, not exact model tokenization.
	estimated := (inputBytes+1)/2 +
		len(messages)*32 +
		outputTokens +
		256

	for _, limit := range []int{
		4096,
		8192,
		16384,
		protocol.MaxInferenceContext,
	} {
		if estimated <= limit {
			return limit
		}
	}

	return protocol.MaxInferenceContext
}

func openAIContextLimitForRequest(
	request *protocol.InferenceRequest,
) int {

	if request == nil {
		return protocol.MaxInferenceContext
	}

	if !protocol.UsesInferenceTools(request) {
		return openAIContextLimit(
			request.Messages,
			&request.MaxTokens,
			nil,
		)
	}

	inputBytes := protocol.InferenceInputBytes(request)

	estimated := (inputBytes+1)/2 +
		len(request.Messages)*32 +
		request.MaxTokens +
		512

	for _, limit := range []int{
		4096,
		8192,
		16384,
		protocol.MaxInferenceContext,
	} {
		if estimated <= limit {
			return limit
		}
	}

	return protocol.MaxInferenceContext
}
