package main

import (
	"ai-cluster/protocol"
	"fmt"
)

type openAIToolStream struct {
	request *protocol.InferenceRequest

	accumulator protocol.InferenceToolStreamAccumulator

	metadata [protocol.MaxInferenceToolCalls]protocol.InferenceToolCall
}

func (s *openAIToolStream) accept(
	delta protocol.InferenceToolCallDelta,
) error {

	if s.request == nil ||
		len(s.request.Tools) == 0 ||
		s.request.ToolChoice == "none" {

		return fmt.Errorf("unexpected streamed tool call")
	}

	if err := protocol.ValidateInferenceToolCallDelta(
		delta,
	); err != nil {
		return err
	}

	if s.request.ParallelToolCalls != nil &&
		!*s.request.ParallelToolCalls &&
		delta.Index != 0 {

		return fmt.Errorf("parallel tool calls disabled")
	}

	current := s.metadata[delta.Index]

	if delta.ID != "" {

		if current.ID != "" {
			return fmt.Errorf("repeated streamed tool identity")
		}

		for _, message := range s.request.Messages {
			for _, call := range message.ToolCalls {
				if call.ID == delta.ID {
					return fmt.Errorf("historical tool identity reused")
				}
			}
		}

		current.ID = delta.ID
	}

	if delta.Type != "" {

		if current.Type != "" {
			return fmt.Errorf("repeated streamed tool type")
		}

		current.Type = delta.Type
	}

	if delta.Function.Name != "" {

		if current.Function.Name != "" {
			return fmt.Errorf("repeated streamed tool name")
		}

		allowed := false

		for _, tool := range s.request.Tools {

			if tool.Function.Name == delta.Function.Name {
				allowed = true
				break
			}
		}

		if !allowed {
			return fmt.Errorf("unregistered streamed tool")
		}

		current.Function.Name = delta.Function.Name
	}

	if delta.Function.Arguments != "" &&
		(current.ID == "" ||
			current.Type != "function" ||
			current.Function.Name == "") {

		return fmt.Errorf("tool arguments received before identity")
	}

	if err := s.accumulator.Apply(delta); err != nil {
		return err
	}

	s.metadata[delta.Index] = current

	return nil
}

func (s *openAIToolStream) verify(
	result *protocol.InferenceResult,
) error {

	if result == nil {
		return fmt.Errorf("missing final inference result")
	}

	calls, err := s.accumulator.Calls()

	if err != nil {
		return err
	}

	if len(calls) != len(result.ToolCalls) {
		return fmt.Errorf("streamed tool count mismatch")
	}

	for i := range calls {
		if calls[i] != result.ToolCalls[i] {
			return fmt.Errorf("streamed tool integrity mismatch")
		}
	}

	return protocol.ValidateInferenceOutput(
		s.request,
		result.Text,
		calls,
		result.FinishReason,
	)
}
