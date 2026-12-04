package main

import (
	"ai-cluster/protocol"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	acmMinToolResultBytes         = 2048
	acmMaxToolResultSummaryBytes  = 8192
	acmMaxToolResultsPerPass      = 8
	acmProtectedRecentToolBatches = 2
)

type acmToolResultCandidate struct {
	Index         int
	ToolCallID    string
	ToolName      string
	OriginalBytes int
}

func selectACMToolResults(
	request *protocol.InferenceRequest,
	recentTurns int,
) ([]acmToolResultCandidate, error) {

	segments, err := segmentACMMessages(
		request, recentTurns,
	)

	if err != nil {
		return nil, err
	}

	if request == nil ||
		!protocol.UsesInferenceTools(request) {

		return nil, nil
	}

	// Resolve original tool identities without
	// modifying or reordering the conversation.

	names := make(map[string]string)

	for _, message := range request.Messages {

		for _, call := range message.ToolCalls {

			names[call.ID] = call.Function.Name
		}
	}

	protectedFrom := len(request.Messages)

	remaining := recentTurns

	for i := len(segments) - 1; i >= 0; i-- {

		segment := segments[i]

		if request.Messages[segment.Start].Role != "user" {
			continue
		}

		protectedFrom = segment.Start

		remaining--

		if remaining == 0 {
			break
		}
	}

	candidates := make(
		[]acmToolResultCandidate, 0,
	)

	var emergency *acmToolResultCandidate

	// Planning estimate only. Native Worker tokenization
	// remains the final execution authority.
	inputBudget := request.ContextTokens - request.MaxTokens

	severePressure := inputBudget > 0 &&
		estimateACMInputTokens(request) > inputBudget

	for _, segment := range segments {

		if request.Messages[segment.Start].Role != "user" {

			continue
		}

		containsSystem := false

		for _, message := range request.Messages[segment.Start:segment.End] {

			if message.Role == "system" {
				containsSystem = true
				break
			}
		}

		if containsSystem {
			continue
		}

		eligibleEnd := segment.End

		// Keep the existing policy for historical turns.
		// Within recent turns, allow completed historical tool
		// batches while protecting the newest complete batches.

		if segment.End > protectedFrom {
			eligibleEnd = acmRecentToolProtectionBoundary(
				request.Messages,
				segment,
			)
		}

		for i := segment.Start; i < segment.End; i++ {

			message := request.Messages[i]

			if message.Role != "tool" ||
				len(message.Content) < acmMinToolResultBytes {

				continue
			}

			name, exists := names[message.ToolCallID]

			if !exists {
				continue
			}

			candidate := acmToolResultCandidate{
				Index:         i,
				ToolCallID:    message.ToolCallID,
				ToolName:      name,
				OriginalBytes: len(message.Content),
			}

			if i < eligibleEnd {

				candidates = append(candidates, candidate)

				continue
			}

			// Recent results remain protected unless there is
			// severe context pressure and no historical candidate.
			//
			// Require the original result to exceed the maximum
			// rendered summary size, guaranteeing byte reduction
			// for any successfully validated replacement.

			if severePressure &&
				candidate.OriginalBytes > acmMaxToolResultSummaryBytes &&
				(emergency == nil ||
					candidate.OriginalBytes > emergency.OriginalBytes) {

				copyOfCandidate := candidate

				emergency = &copyOfCandidate
			}
		}
	}

	// Prefer historical evidence whenever possible.
	// Under severe pressure, if none can be compacted,
	// authorize only the largest protected result.

	if len(candidates) == 0 && emergency != nil {

		candidates = append(candidates, *emergency)
	}

	// Prioritize the largest eligible tool outputs.
	// Keep original ordering in the reconstructed request.

	sort.SliceStable(candidates, func(i, j int) bool {

		return candidates[i].OriginalBytes >
			candidates[j].OriginalBytes
	})

	if len(candidates) > acmMaxToolResultsPerPass {

		candidates = candidates[:acmMaxToolResultsPerPass]
	}

	return candidates, nil
}

type acmToolResultSummary struct {
	Index      int
	ToolCallID string
	Summary    string
}

func applyACMToolResultSummaries(
	request *protocol.InferenceRequest,
	recentTurns int,
	summaries []acmToolResultSummary,
) (*protocol.InferenceRequest, error) {

	candidates, err := selectACMToolResults(
		request, recentTurns,
	)

	if err != nil {
		return nil, err
	}

	if len(summaries) == 0 ||
		len(summaries) > len(candidates) {

		return nil, fmt.Errorf(
			"invalid ACM tool summary count",
		)
	}

	allowed := make(
		map[int]acmToolResultCandidate,
	)

	for _, candidate := range candidates {

		allowed[candidate.Index] = candidate
	}

	compacted := *request

	compacted.Messages = append(
		[]protocol.InferenceMessage(nil),
		request.Messages...,
	)

	seen := make(map[int]bool)

	for _, summary := range summaries {

		candidate, exists := allowed[summary.Index]

		if !exists ||
			seen[summary.Index] ||
			candidate.ToolCallID != summary.ToolCallID {

			return nil, fmt.Errorf(
				"invalid ACM tool summary identity",
			)
		}

		if !utf8.ValidString(summary.Summary) ||
			strings.TrimSpace(summary.Summary) == "" ||
			len(summary.Summary) >
				acmMaxToolResultSummaryBytes {

			return nil, fmt.Errorf(
				"invalid ACM tool summary content",
			)
		}

		original := request.Messages[summary.Index]

		replacement := renderACMToolSummary(
			original.Content,
			summary.Summary,
		)

		if len(replacement) > acmMaxToolResultSummaryBytes {
			return nil, fmt.Errorf(
				"ACM rendered tool summary exceeds limit",
			)
		}

		if len(replacement) >= len(original.Content) {

			return nil, fmt.Errorf(
				"ACM tool summary does not reduce input",
			)
		}

		compacted.Messages[summary.Index].Content =
			replacement

		seen[summary.Index] = true
	}

	if err := protocol.ValidateInferenceRequest(
		&compacted,
	); err != nil {

		return nil, err
	}

	if protocol.InferenceInputBytes(&compacted) >=
		protocol.InferenceInputBytes(request) {

		return nil, fmt.Errorf(
			"ACM tool compaction does not reduce input",
		)
	}

	return &compacted, nil
}

// Return the first protected message index within a recent
// user turn. An assistant message containing multiple tool
// calls constitutes a single batch.
//
// The request has already passed protocol validation, so
// all calls in each batch have matching completed results.
//
// If there are fewer than two batches, protect the entire
// turn. Otherwise protect the latest two batches and
// everything following them.

func acmRecentToolProtectionBoundary(
	messages []protocol.InferenceMessage,
	segment acmMessageSegment,
) int {

	remaining := acmProtectedRecentToolBatches

	for i := segment.End - 1; i >= segment.Start; i-- {

		message := messages[i]

		if message.Role != "assistant" ||
			len(message.ToolCalls) == 0 {

			continue
		}

		remaining--

		if remaining == 0 {
			return i
		}
	}

	return segment.Start
}
