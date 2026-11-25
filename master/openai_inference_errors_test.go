package main

import (
	"ai-cluster/protocol"
	"encoding/json"
	"strings"
	"testing"
)

func TestStoredInferenceFailure(t *testing.T) {

	jobID := strings.Repeat("a", 64)

	cases := []struct {
		name     string
		id       string
		status   protocol.JobStatus
		reason   string
		expected bool
	}{
		{
			"valid context error",
			jobID,
			protocol.JobFailed,
			protocol.InferenceContextExceededError,
			true,
		},
		{
			"private native error",
			jobID,
			protocol.JobFailed,
			"private prompt data",
			false,
		},
		{
			"incorrect job identity",
			strings.Repeat("b", 64),
			protocol.JobFailed,
			protocol.InferenceContextExceededError,
			false,
		},
		{
			"incorrect job status",
			jobID,
			protocol.JobCompleted,
			protocol.InferenceContextExceededError,
			false,
		},
		{
			"unrecognized error",
			jobID,
			protocol.JobFailed,
			"native inference HTTP 400",
			false,
		},
	}

	for _, tc := range cases {

		t.Run(tc.name, func(t *testing.T) {

			raw, err := json.Marshal(protocol.JobResult{
				JobID:  tc.id,
				Status: tc.status,
				Error:  tc.reason,
			})

			if err != nil {
				t.Fatal(err)
			}

			failure := storedInferenceFailure(
				jobID,
				string(raw),
			)

			if isOpenAIContextExceeded(failure) != tc.expected {
				t.Fatalf(
					"unexpected classification: %v",
					failure,
				)
			}

			if strings.Contains(
				failure.Error(),
				"private prompt data",
			) {
				t.Fatal("private worker error leaked")
			}
		})
	}
}

func TestMalformedStoredInferenceFailure(t *testing.T) {

	for _, payload := range []string{
		"",
		"{",
		"null",
		strings.Repeat(
			"x",
			protocol.MaxInferenceResultJSONBytes+1,
		),
	} {

		err := storedInferenceFailure(
			strings.Repeat("a", 64),
			payload,
		)

		if isOpenAIContextExceeded(err) {
			t.Fatal("invalid payload accepted")
		}
	}
}

func TestOpenAIContextErrorPayload(t *testing.T) {

	payload := openAIContextErrorPayload()

	body, ok := payload["error"].(map[string]any)

	if !ok {
		t.Fatal("missing OpenAI error object")
	}

	if body["code"] != protocol.InferenceContextExceededError ||
		body["type"] != "invalid_request_error" ||
		body["param"] != "messages" {

		t.Fatal("invalid OpenAI error mapping")
	}
}
