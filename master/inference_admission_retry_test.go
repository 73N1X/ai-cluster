package main

import (
	"testing"
	"time"
)

func TestInferenceAdmissionAvailabilityRetry(t *testing.T) {

	now := time.Now()

	original := newInferenceAdmissionError(
		409,
		inferenceNoEligibleWorker,
	)
	original.Retryable = true

	delay, terminal := inferenceAdmissionRetryDelay(
		original,
		now,
		now.Add(30*time.Second),
		now.Add(10*time.Second),
	)

	if terminal != nil ||
		delay != performanceAdmissionInterval {

		t.Fatal("availability retry not scheduled")
	}
}

func TestInferenceAdmissionAvailabilityExhaustion(t *testing.T) {

	now := time.Now()

	original := newInferenceAdmissionError(
		409,
		inferenceNoEligibleWorker,
	)
	original.Retryable = true

	delay, terminal := inferenceAdmissionRetryDelay(
		original,
		now,
		now.Add(30*time.Second),
		now,
	)

	if delay != 0 || terminal != original {

		t.Fatal("availability exhaustion changed API error")
	}
}

func TestInferenceAdmissionRetryRemainingBudget(t *testing.T) {

	now := time.Now()

	original := newInferenceAdmissionError(
		409,
		inferenceNoEligibleWorker,
	)
	original.Retryable = true

	delay, terminal := inferenceAdmissionRetryDelay(
		original,
		now,
		now.Add(30*time.Second),
		now.Add(100*time.Millisecond),
	)

	if terminal != nil ||
		delay != 100*time.Millisecond {

		t.Fatal("retry exceeded remaining budget")
	}
}

func TestInferenceAdmissionRetryGlobalDeadline(t *testing.T) {

	now := time.Now()

	original := newInferenceAdmissionError(
		409,
		inferenceNoEligibleWorker,
	)
	original.Retryable = true

	delay, terminal := inferenceAdmissionRetryDelay(
		original,
		now,
		now,
		now.Add(10*time.Second),
	)

	if delay != 0 || terminal != original {

		t.Fatal("global deadline was extended")
	}
}

func TestInferenceAdmissionPermanentErrors(t *testing.T) {

	now := time.Now()

	cases := []*inferenceAdmissionError{

		newInferenceAdmissionError(
			400, "invalid inference request",
		),

		newInferenceAdmissionError(
			503, "automatic inference disabled",
		),

		newInferenceAdmissionError(
			500, "storage error",
		),

		newInferenceAdmissionError(
			409, "worker unavailable",
		),

		newInferenceAdmissionError(
			408, "inference admission cancelled",
		),
	}

	for _, original := range cases {

		delay, terminal := inferenceAdmissionRetryDelay(
			original,
			now,
			now.Add(30*time.Second),
			now.Add(10*time.Second),
		)

		if delay != 0 || terminal != original {

			t.Fatalf(
				"unexpected retry: %d %s",
				original.Status,
				original.Message,
			)
		}
	}
}

func TestInferenceAdmissionBenchmarkRetryCompatibility(t *testing.T) {

	now := time.Now()

	original := newInferenceAdmissionError(
		409,
		performanceAdmissionPending,
	)

	delay, terminal := inferenceAdmissionRetryDelay(
		original,
		now,
		now.Add(30*time.Second),
		time.Time{},
	)

	if terminal != nil ||
		delay != performanceAdmissionInterval {

		t.Fatal("benchmark retry behavior changed")
	}

	delay, terminal = inferenceAdmissionRetryDelay(
		original,
		now,
		now,
		time.Time{},
	)

	if delay != 0 ||
		terminal == nil ||
		terminal.Status != 409 ||
		terminal.Message !=
			"benchmark resources not released in time" {

		t.Fatal("benchmark timeout behavior changed")
	}
}

func TestInferenceAdmissionNoTransitionImmediate(t *testing.T) {

	now := time.Now()

	original := newInferenceAdmissionError(
		409, inferenceNoEligibleWorker,
	)

	delay, terminal := inferenceAdmissionRetryDelay(
		original,
		now,
		now.Add(30*time.Second),
		now.Add(10*time.Second),
	)

	if delay != 0 || terminal != original {
		t.Fatal("ordinary resource exhaustion must remain immediate")
	}
}
