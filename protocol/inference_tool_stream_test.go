package protocol

import (
	"strings"
	"testing"
)

func TestInferenceToolStreamAccumulator(t *testing.T) {

	var accumulator InferenceToolStreamAccumulator

	first := InferenceToolCallDelta{
		Index: 0,
		ID:    "call_001",
		Type:  "function",
		Function: InferenceFunctionCallDelta{
			Name:      "read_file",
			Arguments: `{"path":`,
		},
	}

	second := InferenceToolCallDelta{
		Index: 1,
		ID:    "call_002",
		Type:  "function",
		Function: InferenceFunctionCallDelta{
			Name:      "read_file",
			Arguments: `{"path":`,
		},
	}

	fragments := []InferenceToolCallDelta{
		first,
		second,
		{
			Index: 0,
			Function: InferenceFunctionCallDelta{
				Arguments: `"main.go"}`,
			},
		},
		{
			Index: 1,
			Function: InferenceFunctionCallDelta{
				Arguments: `"go.mod"}`,
			},
		},
	}

	for _, fragment := range fragments {

		if err := accumulator.Apply(fragment); err != nil {
			t.Fatal(err)
		}
	}

	calls, err := accumulator.Calls()

	if err != nil {
		t.Fatal(err)
	}

	if len(calls) != 2 ||
		calls[0].ID != "call_001" ||
		calls[1].ID != "call_002" ||
		calls[0].Function.Arguments != `{"path":"main.go"}` ||
		calls[1].Function.Arguments != `{"path":"go.mod"}` {

		t.Fatal("tool call reconstruction mismatch")
	}

	t.Log("Parallel tool calls reconstructed correctly")

	invalid := []InferenceToolCallDelta{
		{
			Index: 0,
			ID:    "modified_identity",
		},
		{
			Index: 0,
			Function: InferenceFunctionCallDelta{
				Name: "modified_function",
			},
		},
		{
			Index: 5,
			ID:    "call_005",
		},
		{
			Index: -1,
			ID:    "invalid_index",
		},
		{
			Index: 1,
			ID:    "call_001",
		},
		{
			Index: 2,
			ID:    "call_001",
		},
		{
			Index: 0,
			Function: InferenceFunctionCallDelta{
				Arguments: strings.Repeat(
					"x", MaxInferenceDeltaBytes+1,
				),
			},
		},
	}

	for i, fragment := range invalid {

		if accumulator.Apply(fragment) == nil {
			t.Fatalf("invalid fragment accepted: %d", i)
		}
	}

	var incomplete InferenceToolStreamAccumulator

	if err := incomplete.Apply(first); err != nil {
		t.Fatal(err)
	}

	if _, err := incomplete.Calls(); err == nil {
		t.Fatal("incomplete tool arguments accepted")
	}

	t.Log("Malformed and incomplete tool calls rejected")
}

func TestStructuredInferenceStreamDelta(t *testing.T) {

	delta := &InferenceStreamDelta{
		JobID:    strings.Repeat("a", 64),
		Sequence: 1,

		ToolCalls: []InferenceToolCallDelta{
			{
				Index: 0,
				ID:    "call_001",
				Type:  "function",
				Function: InferenceFunctionCallDelta{
					Name:      "read_file",
					Arguments: `{"path":`,
				},
			},
		},
	}

	if err := ValidateInferenceStreamDelta(delta); err != nil {
		t.Fatal(err)
	}

	delta.Content = "Reading file"

	if err := ValidateInferenceStreamDelta(delta); err != nil {
		t.Fatal(err)
	}

	delta.Content = ""
	delta.ToolCalls = nil

	if ValidateInferenceStreamDelta(delta) == nil {
		t.Fatal("empty structured delta accepted")
	}

	delta.Content = "Legacy text fragment"

	if err := ValidateInferenceStreamDelta(delta); err != nil {
		t.Fatal(err)
	}

	t.Log("Legacy text compatibility verified")
}
