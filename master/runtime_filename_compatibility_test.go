package main

import "testing"

func TestWorkerSupportsExtendedRuntimeFilenames(t *testing.T) {
	cases := []struct {
		version  string
		expected bool
	}{
		{"", false},
		{"unknown", false},
		{"0.7.99-dev", false},
		{"0.8.0-dev", false},
		{"0.8.4-dev", false},
		{"0.8.5-dev", true},
		{"0.8.6-dev", true},
		{"0.8.10-dev", true},
		{"0.9.0-dev", true},
		{"1.0.0-dev", true},
		{"0.8.5", false},
		{"0.8.5-dev-invalid", false},
		{"99999999999999999999.0.0-dev", false},
	}

	for _, tc := range cases {
		if actual := workerSupportsExtendedRuntimeFilenames(tc.version); actual != tc.expected {
			t.Errorf(
				"version %q: got %v, expected %v",
				tc.version,
				actual,
				tc.expected,
			)
		}
	}
}
