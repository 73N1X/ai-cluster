package main

import (
	"time"
)

const inferenceAvailabilityWait = 10 * time.Second

const inferenceNoEligibleWorker = "no eligible inference worker"

// Only explicitly recognized automatic admission
// failures are eligible for bounded reevaluation.
func inferenceAdmissionRetryDelay(
	admissionErr *inferenceAdmissionError,
	now time.Time,
	benchmarkDeadline time.Time,
	availabilityDeadline time.Time,
) (time.Duration, *inferenceAdmissionError) {

	if admissionErr == nil {
		return 0, nil
	}

	if admissionErr.Status != 409 {
		return 0, admissionErr
	}

	var deadline time.Time

	switch admissionErr.Message {

	case performanceAdmissionPending:

		deadline = benchmarkDeadline

	case inferenceNoEligibleWorker:

		if !admissionErr.Retryable {
			return 0, admissionErr
		}

		deadline = availabilityDeadline

		if benchmarkDeadline.Before(deadline) {
			deadline = benchmarkDeadline
		}

	default:

		return 0, admissionErr
	}

	remaining := deadline.Sub(now)

	if remaining <= 0 {

		if admissionErr.Message ==
			performanceAdmissionPending {

			return 0, newInferenceAdmissionError(
				409,
				"benchmark resources not released in time",
			)
		}

		// Preserve the existing API error mapping.
		return 0, admissionErr
	}

	delay := performanceAdmissionInterval

	if remaining < delay {
		delay = remaining
	}

	return delay, nil
}
