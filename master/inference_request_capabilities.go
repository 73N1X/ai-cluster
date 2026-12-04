package main

import "ai-cluster/protocol"

func inferenceRequestSupported(
	node *protocol.Node,
	request *protocol.InferenceRequest,
) bool {
	if node == nil ||
		node.Capabilities == nil ||
		request == nil {
		return false
	}

	caps := node.Capabilities

	if request.BenchmarkProfile != "" &&
		request.BenchmarkProfile != protocol.PerformanceBasicV1 {

		if !caps.ProgressivePerformance ||
			!caps.ChatMessages {

			return false
		}

		if !protocol.ValidPerformanceBenchmark(request) {
			return false
		}
	}

	if protocol.RequiresExtendedToolInput(request) &&
		!caps.ExtendedToolInput {
		return false
	}

	if protocol.UsesInferenceTools(request) &&
		!caps.ToolCalling {
		return false
	}

	if !caps.ChatMessages &&
		!protocol.LegacyInferenceLimits(request) {
		return false
	}

	if len(request.Messages) != 0 &&
		(!caps.ChatMessages ||
			!masterControlConnected(node.ID)) {
		return false
	}

	if request.Stream &&
		(!caps.ChatMessages ||
			!caps.InferenceStreaming ||
			!masterControlConnected(node.ID)) {
		return false
	}

	return true
}
