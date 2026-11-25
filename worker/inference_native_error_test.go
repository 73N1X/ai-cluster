package main

import (
	"errors"
	"strings"
	"testing"
)

func TestNativeInferenceErrorClassification(t *testing.T) {

	cases := []struct {
		name            string
		status          int
		body            string
		contextExceeded bool
	}{
		{
			"nested context error",
			400,
			`{"error":{"type":"exceed_context_size_error","message":"private prompt"}}`,
			true,
		},
		{
			"direct context error",
			400,
			`{"type":"exceed_context_size_error"}`,
			true,
		},
		{
			"ordinary bad request",
			400,
			`{"error":{"type":"invalid_request_error"}}`,
			false,
		},
		{
			"server error",
			500,
			`{"error":{"type":"exceed_context_size_error"}}`,
			false,
		},
		{
			"malformed JSON",
			400,
			`{"error":`,
			false,
		},
		{
			"message is not error type",
			400,
			`{"error":{"message":"exceed_context_size_error"}}`,
			false,
		},
		{
			"oversized response",
			400,
			strings.Repeat("x", maxNativeErrorBytes+1),
			false,
		},
	}

	for _, tc := range cases {

		t.Run(tc.name, func(t *testing.T) {

			err := readNativeInferenceError(
				tc.status,
				strings.NewReader(tc.body),
			)

			if errors.Is(
				err,
				errNativeContextExceeded,
			) != tc.contextExceeded {

				t.Fatalf(
					"unexpected classification: %v",
					err,
				)
			}

			if strings.Contains(
				err.Error(),
				"private prompt",
			) {
				t.Fatal("private native error leaked")
			}
		})
	}
}
