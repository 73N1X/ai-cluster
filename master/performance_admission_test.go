package main

import (
	"context"
	"testing"
)

func TestPerformancePendingAdmissionPriority(t *testing.T) {

	setupJobTest(t)

	ctx := context.Background()

	foregroundAdmissionWaiters.Add(1)

	defer foregroundAdmissionWaiters.Add(-1)

	tx, err := db.BeginTx(ctx, nil)

	if err != nil {
		t.Fatal(err)
	}

	defer tx.Rollback()

	pending, err :=
		foregroundInferencePending(ctx, tx)

	if err != nil {
		t.Fatal(err)
	}

	if !pending {
		t.Fatal(
			"benchmark scheduling allowed during foreground admission",
		)
	}
}

func TestPerformanceAdmissionCancelledContext(t *testing.T) {

	ctx, cancel := context.WithCancel(
		context.Background(),
	)

	cancel()

	request := inferenceAdmissionRequest{
		WorkerID:  "auto",
		Inference: nil,
	}

	// Verify that the automatic admission wait
	// counter does not leak on an interrupted request.

	before := foregroundAdmissionWaiters.Load()

	_, _ = admitInferenceJob(ctx, request)

	after := foregroundAdmissionWaiters.Load()

	if before != after {
		t.Fatal("foreground admission counter leaked")
	}
}
