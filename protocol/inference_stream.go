package protocol

import (
	"encoding/hex"
	"fmt"
	"unicode/utf8"
)

const (
	ControlInferenceDelta  = "inference_delta"
	ControlInferenceCancel = "inference_cancel"
	ControlInferenceAck    = "inference_ack"

	MaxInferenceDeltaBytes       = 4096
	MaxInferenceStreamFrameBytes = 32768
	MaxInferenceStreamFrames     = 16384
)

type InferenceStreamDelta struct {
	JobID    string `json:"job_id"`
	Sequence uint64 `json:"sequence"`
	Content  string `json:"content"`

	ToolCalls []InferenceToolCallDelta `json:"tool_calls,omitempty"`
}

func ValidateInferenceStreamDelta(
	delta *InferenceStreamDelta,
) error {
	if delta == nil {
		return fmt.Errorf("missing inference delta")
	}

	if len(delta.JobID) != 64 {
		return fmt.Errorf("invalid stream job identity")
	}

	if _, err := hex.DecodeString(delta.JobID); err != nil {
		return fmt.Errorf("invalid stream job identity")
	}

	if delta.Sequence == 0 ||
		delta.Sequence > MaxInferenceStreamFrames {
		return fmt.Errorf("invalid stream sequence")
	}

	if len(delta.Content) == 0 &&
		len(delta.ToolCalls) == 0 {

		return fmt.Errorf("empty inference delta")
	}

	if len(delta.Content) > MaxInferenceDeltaBytes ||
		!utf8.ValidString(delta.Content) {

		return fmt.Errorf("invalid stream content")
	}

	if len(delta.ToolCalls) > MaxInferenceToolCalls {
		return fmt.Errorf("too many tool deltas")
	}

	for _, call := range delta.ToolCalls {
		if err := ValidateInferenceToolCallDelta(call); err != nil {
			return err
		}
	}

	if len(delta.ToolCalls) != 0 &&
		len(delta.Content)+InferenceToolDeltaBytes(delta.ToolCalls) >
			MaxInferenceDeltaBytes {

		return fmt.Errorf("structured stream delta exceeds limit")
	}

	return nil
}

type InferenceStreamControl struct {
	JobID    string `json:"job_id"`
	Sequence uint64 `json:"sequence,omitempty"`
}
