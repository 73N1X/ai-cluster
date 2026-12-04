package main

import (
	"ai-cluster/protocol"
	"testing"
)

func TestPerformanceModelCandidatesEmptyNode(t *testing.T) {

	if len(performanceInstalledModelIDs(nil)) != 0 {
		t.Fatal("nil node accepted")
	}

	if len(performanceModelCandidates(nil)) != 0 {
		t.Fatal("nil node generated candidates")
	}

	node := &protocol.Node{}

	if len(performanceModelCandidates(node)) != 0 {
		t.Fatal("empty node generated candidates")
	}
}

func TestPerformanceModelCandidateOrder(t *testing.T) {

	candidates := []performanceModelCandidate{
		{
			ModelID: "model-a",
			Request: &protocol.InferenceRequest{
				ContextTokens: 32768,
			},
		},
		{
			ModelID: "model-b",
			Request: &protocol.InferenceRequest{
				ContextTokens: 1024,
			},
		},
		{
			ModelID: "model-a",
			Request: &protocol.InferenceRequest{
				ContextTokens: 4096,
			},
		},
		{
			ModelID: "model-b",
			Request: &protocol.InferenceRequest{
				ContextTokens: 4096,
			},
		},
		{
			ModelID: "model-a",
			Request: &protocol.InferenceRequest{
				ContextTokens: 1024,
			},
		},
	}

	sortPerformanceModelCandidates(candidates)

	expectedContexts := []int{
		1024, 1024, 4096, 4096, 32768,
	}

	expectedModels := []string{
		"model-a", "model-b",
		"model-a", "model-b",
		"model-a",
	}

	for i, candidate := range candidates {

		if candidate.Request.ContextTokens !=
			expectedContexts[i] {

			t.Fatal("invalid progressive context order")
		}

		if candidate.ModelID != expectedModels[i] {

			t.Fatal("invalid model ordering")
		}
	}
}
