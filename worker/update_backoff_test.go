package main

import (
	"testing"
	"time"
)

func TestUpdateBackoff(t *testing.T) {
	expected := []time.Duration{
		15 * time.Second,
		30 * time.Second,
		60 * time.Second,
		120 * time.Second,
		240 * time.Second,
		300 * time.Second,
		300 * time.Second,
	}

	var current time.Duration

	for i, want := range expected {
		current = nextUpdateBackoff(current)

		if current != want {
			t.Fatalf(
				"Attempt %d: got %s, expected %s",
				i+1, current, want,
			)
		}
	}
}

func TestUpdateBackoffReset(t *testing.T) {
	current := nextUpdateBackoff(5 * time.Minute)

	if current != updateRetryMax {
		t.Fatal("Retry limit exceeded")
	}

	current = nextUpdateBackoff(0)

	if current != updateRetryMin {
		t.Fatal("Backoff reset failed")
	}
}
