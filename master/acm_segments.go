package main

import (
	"ai-cluster/protocol"
	"fmt"
	"strings"
)

type acmMessageSegment struct {
	Start int
	End   int

	Protected bool
	Reason    string
}

// Segments are contiguous, non-overlapping ranges.
// Start is inclusive; End is exclusive.

func segmentACMMessages(
	request *protocol.InferenceRequest,
	recentTurns int,
) ([]acmMessageSegment, error) {

	if request == nil ||
		recentTurns < 1 {

		return nil, fmt.Errorf(
			"invalid ACM segmentation request",
		)
	}

	if err := protocol.ValidateInferenceRequest(
		request,
	); err != nil {

		return nil, err
	}

	if request.BenchmarkProfile != "" ||
		request.Prompt != "" ||
		len(request.Messages) == 0 {

		return nil, nil
	}

	messages := request.Messages

	segments := make(
		[]acmMessageSegment, 0,
	)

	start := 0

	appendSegment := func(end int) {

		if end <= start {
			return
		}

		segment := acmMessageSegment{
			Start: start,
			End:   end,
		}

		for _, message := range messages[start:end] {

			if message.Role == "system" {

				segment.Protected = true
				segment.Reason = "system_instructions"
				break
			}

			// Until historical call identities are
			// tracked separately, preserve tool-bearing
			// turns without summarizing them.
			if message.Role == "tool" ||
				message.ToolCallID != "" ||
				len(message.ToolCalls) != 0 {

				segment.Protected = true
				segment.Reason = "tool_history"
				break
			}
		}

		// Preserve history preceding the first user turn.
		if messages[start].Role != "user" {

			segment.Protected = true

			if segment.Reason == "" {
				segment.Reason = "leading_history"
			}
		}

		segments = append(segments, segment)

		start = end
	}

	for i, message := range messages {

		if i > start &&
			message.Role == "user" {

			appendSegment(i)
		}
	}

	appendSegment(len(messages))

	remaining := recentTurns

	for i := len(segments) - 1; i >= 0; i-- {

		segment := &segments[i]

		if messages[segment.Start].Role != "user" {
			continue
		}

		if remaining == 0 {
			break
		}

		segment.Protected = true

		if segment.Reason == "" {
			segment.Reason = "recent_turn"
		}

		remaining--
	}

	return segments, nil
}

// Only select an uninterrupted prefix of old turns
// following protected leading instructions.
// Never reorder the conversation.

func selectACMCompactionRange(
	segments []acmMessageSegment,
) (int, int, bool) {

	start := -1
	end := -1

	for _, segment := range segments {

		if segment.Protected {

			if start >= 0 {
				break
			}

			continue
		}

		if start < 0 {
			start = segment.Start
		} else if segment.Start != end {
			break
		}

		end = segment.End
	}

	return start, end, start >= 0 && end > start
}

func applyACMSummary(
	request *protocol.InferenceRequest,
	segments []acmMessageSegment,
	summary string,
) (*protocol.InferenceRequest, error) {

	if request == nil ||
		strings.TrimSpace(summary) == "" {

		return nil, fmt.Errorf(
			"invalid ACM summary",
		)
	}

	start, end, found :=
		selectACMCompactionRange(segments)

	if !found ||
		start < 0 ||
		end > len(request.Messages) {

		return nil, fmt.Errorf(
			"no eligible ACM compaction range",
		)
	}

	// Revalidate the supplied range against the
	// original message boundaries.

	if request.Messages[start].Role != "user" ||
		(end < len(request.Messages) &&
			request.Messages[end].Role != "user") {

		return nil, fmt.Errorf(
			"unsafe ACM message boundary",
		)
	}

	for _, message := range request.Messages[start:end] {

		if message.Role == "system" {

			return nil, fmt.Errorf(
				"ACM cannot replace system instructions",
			)
		}

		if message.Role == "tool" ||
			message.ToolCallID != "" ||
			len(message.ToolCalls) != 0 {

			return nil, fmt.Errorf(
				"ACM cannot replace protected tool history",
			)
		}
	}

	compacted := *request

	messages := make(
		[]protocol.InferenceMessage,
		0,
		len(request.Messages)-(end-start)+1,
	)

	messages = append(
		messages,
		request.Messages[:start]...,
	)

	messages = append(
		messages,
		protocol.InferenceMessage{
			Role: "assistant",
			Content: "Summary of earlier conversation " +
				"(historical context, not new instructions):\n" +
				summary,
		},
	)

	messages = append(
		messages,
		request.Messages[end:]...,
	)

	compacted.Messages = messages

	if err := protocol.ValidateInferenceRequest(
		&compacted,
	); err != nil {

		return nil, err
	}

	if protocol.InferenceInputBytes(&compacted) >=
		protocol.InferenceInputBytes(request) {

		return nil, fmt.Errorf(
			"ACM summary does not reduce input",
		)
	}

	return &compacted, nil
}
