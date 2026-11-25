package main

import (
	"ai-cluster/protocol"
	"strings"
	"testing"
)

func TestExtendedToolInputCapabilityFilter(t *testing.T) {

	node := &protocol.Node{
		Capabilities: &protocol.WorkerCapabilities{
			ToolCalling:        true,
			ChatMessages:       true,
			InferenceExecution: true,
		},
	}

	request := &protocol.InferenceRequest{
		Tools: []protocol.InferenceTool{
			{
				Type: "function",
				Function: protocol.InferenceToolFunction{
					Name:        "test_tool",
					Description: strings.Repeat("a", 8192),
				},
			},
		},
	}

	if !inferenceRequestSupported(node, request) {
		t.Fatal("Legacy worker rejected legacy-sized input")
	}

	request.Tools[0].Function.Description =
		strings.Repeat("a", 8249)

	if inferenceRequestSupported(node, request) {
		t.Fatal("Legacy worker accepted extended input")
	}

	node.Capabilities.ExtendedToolInput = true

	if !inferenceRequestSupported(node, request) {
		t.Fatal("Extended worker rejected supported input")
	}

	node.Capabilities.ToolCalling = false

	if inferenceRequestSupported(node, request) {
		t.Fatal("Worker without tool calling accepted tools")
	}
}
