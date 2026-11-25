package main

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const nativeTestStream = `data: {"choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":null}]}

data: {"choices":[{"index":0,"delta":{"content":"Hello"},"finish_reason":null}]}

data: {"choices":[{"index":0,"delta":{"content":" world"},"finish_reason":null}]}

data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

data: {"choices":[],"usage":{"prompt_tokens":12,"completion_tokens":2,"total_tokens":14},"timings":{"prompt_ms":100,"predicted_ms":50,"prompt_per_second":120,"predicted_per_second":40}}

data: [DONE]

`

func TestNativeInferenceStream(t *testing.T) {
	var delivered strings.Builder
	count := 0

	result, err := readNativeInferenceStream(
		context.Background(),
		strings.NewReader(nativeTestStream),
		func(content string) error {
			delivered.WriteString(content)
			count++
			return nil
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if delivered.String() != "Hello world" || count != 2 {
		t.Fatal("Incorrect progressive content")
	}

	if len(result.Choices) != 1 ||
		result.Choices[0].Message.Content != delivered.String() ||
		result.Choices[0].FinishReason != "stop" {

		t.Fatal("Incorrect reconstructed completion")
	}

	if result.Usage.PromptTokens != 12 ||
		result.Usage.CompletionTokens != 2 ||
		result.Usage.TotalTokens != 14 {

		t.Fatal("Token usage lost during finalization")
	}

	if result.Timings.PredictedPerSecond != 40 {
		t.Fatal("Native timing metrics lost")
	}
}

func TestNativeInferenceStreamInvalid(t *testing.T) {
	cases := map[string]string{
		"missing_done": strings.Replace(
			nativeTestStream, "data: [DONE]\n\n", "", 1,
		),

		"missing_usage": strings.Replace(
			nativeTestStream, `"usage":`, `"ignored_usage":`, 1,
		),

		"missing_timings": strings.Replace(
			nativeTestStream, `"timings":`, `"ignored_timings":`, 1,
		),

		"invalid_finish": strings.Replace(
			nativeTestStream, `"stop"`, `"tool_calls"`, 1,
		),

		"invalid_index": strings.Replace(
			nativeTestStream, `"index":0`, `"index":1`, 1,
		),

		"invalid_json": "data: {invalid}\n\n",
	}

	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := readNativeInferenceStream(
				context.Background(),
				strings.NewReader(input),
				func(string) error { return nil },
			)

			if err == nil {
				t.Fatal("Invalid stream accepted")
			}
		})
	}
}

func TestNativeInferenceStreamConsumerFailure(t *testing.T) {
	expected := errors.New("transport interrupted")

	_, err := readNativeInferenceStream(
		context.Background(),
		strings.NewReader(nativeTestStream),
		func(string) error {
			return expected
		},
	)

	if !errors.Is(err, expected) {
		t.Fatal("Consumer failure was not propagated")
	}
}

func TestNativeInferenceStreamCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := readNativeInferenceStream(
		ctx,
		strings.NewReader(nativeTestStream),
		func(string) error {
			t.Fatal("Cancelled stream delivered content")
			return nil
		},
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatal("Stream cancellation was not propagated")
	}
}

func TestNativeStreamContextExceeded(t *testing.T) {

	input := `data: {"error":{"type":"exceed_context_size_error","message":"private prompt data"}}

`

	_, err := readNativeInferenceStream(
		context.Background(),
		strings.NewReader(input),
		func(string) error {
			t.Fatal("Unexpected content delivery")
			return nil
		},
	)

	if !errors.Is(err, errNativeContextExceeded) {

		t.Fatalf(
			"Incorrect context error classification: %v",
			err,
		)
	}

	if strings.Contains(
		err.Error(),
		"private prompt data",
	) {

		t.Fatal("Private native stream error leaked")
	}
}

func TestNativeStreamUnknownError(t *testing.T) {

	input := `data: {"error":{"type":"server_error","message":"private internal data"}}

`

	_, err := readNativeInferenceStream(
		context.Background(),
		strings.NewReader(input),
		func(string) error {
			t.Fatal("Unexpected content delivery")
			return nil
		},
	)

	if err == nil {
		t.Fatal("Native server error ignored")
	}

	if errors.Is(err, errNativeContextExceeded) {
		t.Fatal("Server error misclassified as context overflow")
	}

	if strings.Contains(
		err.Error(),
		"private internal data",
	) {

		t.Fatal("Private native stream error leaked")
	}
}
