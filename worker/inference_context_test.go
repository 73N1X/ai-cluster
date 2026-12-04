package main

import (
	"errors"
	"testing"
)

func TestNativeContextBudget(t *testing.T) {

	cases := []struct {
		name     string
		prompt   int
		context  int
		output   int
		valid    bool
		exceeded bool
	}{
		{"small request", 100, 8192, 512, true, false},
		{"exact boundary", 28672, 32768, 4096, true, false},
		{"one token overflow", 28673, 32768, 4096, false, true},
		{"full context", 32768, 32768, 4096, false, true},
		{"oversized prompt", 40000, 32768, 4096, false, true},
		{"invalid prompt", 0, 32768, 4096, false, false},
		{"invalid context", 100, 0, 4096, false, false},
		{"invalid output", 100, 32768, 0, false, false},
		{"output exceeds context", 100, 4096, 8192, false, false},
	}

	for _, tc := range cases {

		t.Run(tc.name, func(t *testing.T) {

			err := validateNativeContextBudget(
				tc.prompt,
				tc.context,
				tc.output,
			)

			if (err == nil) != tc.valid {
				t.Fatalf(
					"unexpected validation result: %v",
					err,
				)
			}

			if errors.Is(
				err,
				errNativeContextExceeded,
			) != tc.exceeded {

				t.Fatalf(
					"unexpected error classification: %v",
					err,
				)
			}
		})
	}
}
