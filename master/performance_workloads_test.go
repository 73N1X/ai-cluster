package main

import (
	"ai-cluster/protocol"
	"testing"
)

func TestPerformanceWorkloadNegotiation(t *testing.T) {

	if len(performanceWorkloadsForNode(nil)) != 0 {
		t.Fatal("nil node accepted")
	}

	node := &protocol.Node{
		Capabilities: &protocol.WorkerCapabilities{},
	}

	workloads := performanceWorkloadsForNode(node)

	if len(workloads) != 1 ||
		workloads[0].Profile != protocol.PerformanceBasicV1 {

		t.Fatal("legacy workload compatibility broken")
	}

	node.Capabilities.ProgressivePerformance = true

	if len(performanceWorkloadsForNode(node)) != 1 {
		t.Fatal("extended capability requirements bypassed")
	}

	node.Capabilities.ChatMessages = true

	workloads = performanceWorkloadsForNode(node)

	if len(workloads) != len(protocol.PerformanceWorkloads()) {
		t.Fatal("progressive workloads unavailable")
	}

	for i := 1; i < len(workloads); i++ {

		if workloads[i].ContextTokens <=
			workloads[i-1].ContextTokens {

			t.Fatal("incorrect workload order")
		}
	}
}

func TestProgressiveRequestRequiresCapability(t *testing.T) {

	node := &protocol.Node{
		Capabilities: &protocol.WorkerCapabilities{},
	}

	request, ok := protocol.PerformanceBenchmarkRequest(
		protocol.PerformanceContext8KV1,
		"GPU-12345678-1234-1234-1234-123456789abc",
		"generic-runtime",
		13000,
	)

	if !ok {
		t.Fatal("cannot construct workload")
	}

	if inferenceRequestSupported(node, request) {
		t.Fatal("legacy Worker accepted progressive workload")
	}

	node.Capabilities.ProgressivePerformance = true

	if inferenceRequestSupported(node, request) {
		t.Fatal("Worker accepted workload without chat capability")
	}

	node.Capabilities.ChatMessages = true

	if !inferenceRequestSupported(node, request) {
		t.Fatal("capable Worker rejected")
	}

	modified := *request
	modified.Prompt += " unauthorized modification"

	if inferenceRequestSupported(node, &modified) {
		t.Fatal("modified benchmark accepted")
	}

	modified = *request
	modified.BenchmarkProfile = "unknown-profile"

	if inferenceRequestSupported(node, &modified) {
		t.Fatal("unknown benchmark accepted")
	}
}

func TestPerformanceCandidateProgressiveOrder(t *testing.T) {

	candidates := []*protocol.InferenceRequest{
		{ContextTokens: 32768},
		{ContextTokens: 8192},
		{ContextTokens: 1024},
		{ContextTokens: 4096},
	}

	candidates = sortPerformanceCandidates(candidates)

	expected := []int{1024, 4096, 8192, 32768}

	for i, contextTokens := range expected {

		if candidates[i].ContextTokens != contextTokens {
			t.Fatal("incorrect candidate ordering")
		}
	}
}
