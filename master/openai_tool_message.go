package main

import "ai-cluster/protocol"

func openAIInferenceMessage(
	result *protocol.InferenceResult,
) map[string]any {

	message := map[string]any{
		"role":    "assistant",
		"content": result.Text,
	}

	if len(result.ToolCalls) != 0 {

		if result.Text == "" {
			message["content"] = nil
		}

		message["tool_calls"] = result.ToolCalls
	}

	return message
}
