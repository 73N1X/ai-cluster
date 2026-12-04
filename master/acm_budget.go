package main

import (
	"ai-cluster/protocol"
	"fmt"
)

const (
	acmDefaultThreshold   = 80
	acmDefaultTarget      = 50
	acmDefaultRecentTurns = 2
)

type acmContextBudget struct {
	ContextTokens    int
	GenerationTokens int
	InputTokens      int
	TriggerTokens    int
	TargetTokens     int
}

func newACMContextBudget(
	contextTokens int,
	generationTokens int,
	threshold int,
	target int,
) (acmContextBudget, error) {

	var budget acmContextBudget

	if contextTokens < protocol.MinInferenceContext ||
		contextTokens > protocol.MaxInferenceContext ||
		generationTokens <= 0 ||
		generationTokens > protocol.MaxInferenceTokens ||
		generationTokens >= contextTokens {

		return budget, fmt.Errorf(
			"invalid ACM context budget",
		)
	}

	if threshold < 50 ||
		threshold > 95 ||
		target < 20 ||
		target >= threshold {

		return budget, fmt.Errorf(
			"invalid ACM compaction policy",
		)
	}

	input := contextTokens - generationTokens

	budget = acmContextBudget{
		ContextTokens:    contextTokens,
		GenerationTokens: generationTokens,
		InputTokens:      input,
		TriggerTokens:    input * threshold / 100,
		TargetTokens:     input * target / 100,
	}

	return budget, nil
}

func (b acmContextBudget) ShouldCompact(
	promptTokens int,
) bool {

	return promptTokens > 0 &&
		promptTokens >= b.TriggerTokens
}

func (b acmContextBudget) Fits(
	promptTokens int,
) bool {

	return promptTokens > 0 &&
		promptTokens <= b.InputTokens
}

// This is a planning estimate, not native tokenization.
// Never use this function to bypass Worker preflight.

func estimateACMInputTokens(
	request *protocol.InferenceRequest,
) int {

	if request == nil {
		return 0
	}

	estimated :=
		(protocol.InferenceInputBytes(request)+3)/4 +
			len(request.Messages)*32 +
			256

	return estimated
}

// Conservative activation heuristic.
// Native Worker tokenization remains authoritative.
func estimateACMTriggerTokens(
	request *protocol.InferenceRequest,
) int {

	if request == nil {
		return 0
	}

	overhead := 256

	if protocol.UsesInferenceTools(request) {
		overhead = 512
	}

	return (protocol.InferenceInputBytes(request)+1)/2 +
		len(request.Messages)*32 +
		overhead
}
