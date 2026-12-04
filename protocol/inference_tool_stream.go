package protocol

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

type InferenceToolCallDelta struct {
	Index int `json:"index"`

	ID string `json:"id,omitempty"`

	Type string `json:"type,omitempty"`

	Function InferenceFunctionCallDelta `json:"function"`
}

type InferenceFunctionCallDelta struct {
	Name string `json:"name,omitempty"`

	Arguments string `json:"arguments,omitempty"`
}

func ValidateInferenceToolCallDelta(
	delta InferenceToolCallDelta,
) error {

	if delta.Index < 0 ||
		delta.Index >= MaxInferenceToolCalls {

		return fmt.Errorf("invalid tool delta index")
	}

	if delta.ID != "" &&
		!inferenceToolIDPattern.MatchString(delta.ID) {

		return fmt.Errorf("invalid tool delta identity")
	}

	if delta.Type != "" &&
		delta.Type != "function" {

		return fmt.Errorf("invalid tool delta type")
	}

	if delta.Function.Name != "" &&
		!inferenceToolNamePattern.MatchString(
			delta.Function.Name,
		) {

		return fmt.Errorf("invalid tool delta name")
	}

	if !utf8.ValidString(delta.Function.Arguments) ||
		len(delta.Function.Arguments) > MaxInferenceDeltaBytes {

		return fmt.Errorf("invalid tool delta arguments")
	}

	if delta.ID == "" &&
		delta.Type == "" &&
		delta.Function.Name == "" &&
		delta.Function.Arguments == "" {

		return fmt.Errorf("empty tool delta")
	}

	return nil
}

type InferenceToolStreamAccumulator struct {
	calls []InferenceToolCall

	argumentBytes int
}

func (a *InferenceToolStreamAccumulator) Apply(
	delta InferenceToolCallDelta,
) error {

	if err := ValidateInferenceToolCallDelta(delta); err != nil {
		return err
	}

	if delta.Index > len(a.calls) {
		return fmt.Errorf("noncontiguous tool call index")
	}

	var call InferenceToolCall

	if delta.Index < len(a.calls) {
		call = a.calls[delta.Index]
	}

	if delta.ID != "" {

		if call.ID != "" && call.ID != delta.ID {
			return fmt.Errorf("tool identity changed")
		}

		for i, existing := range a.calls {
			if i != delta.Index &&
				existing.ID == delta.ID {

				return fmt.Errorf("duplicate streamed tool identity")
			}
		}

		call.ID = delta.ID
	}

	if delta.Type != "" {

		if call.Type != "" && call.Type != delta.Type {
			return fmt.Errorf("tool type changed")
		}

		call.Type = delta.Type
	}

	if delta.Function.Name != "" {

		if call.Function.Name != "" &&
			call.Function.Name != delta.Function.Name {

			return fmt.Errorf("tool function changed")
		}

		call.Function.Name = delta.Function.Name
	}

	fragment := delta.Function.Arguments

	if len(call.Function.Arguments)+len(fragment) >
		MaxInferenceToolArgumentsBytes {

		return fmt.Errorf("streamed tool arguments exceed limit")
	}

	if a.argumentBytes+len(fragment) >
		MaxInferenceToolsBytes {

		return fmt.Errorf("streamed tool output exceeds limit")
	}

	call.Function.Arguments += fragment

	if delta.Index == len(a.calls) {
		a.calls = append(a.calls, call)
	} else {
		a.calls[delta.Index] = call
	}

	a.argumentBytes += len(fragment)

	return nil
}

func (a *InferenceToolStreamAccumulator) Calls() (
	[]InferenceToolCall,
	error,
) {

	if err := ValidateInferenceToolCalls(a.calls); err != nil {
		return nil, err
	}

	return append(
		[]InferenceToolCall(nil),
		a.calls...,
	), nil
}

func InferenceToolDeltaBytes(
	deltas []InferenceToolCallDelta,
) int {

	raw, err := json.Marshal(deltas)

	if err != nil {
		return MaxInferenceDeltaBytes + 1
	}

	return len(raw)
}
