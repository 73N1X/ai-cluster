package main

import (
	"context"
	"testing"
	"time"
)

func TestAvailabilityExecutionKeepsResultContext(t *testing.T) {

	controller := newAvailabilityController()

	workerCtx, stop := context.WithCancel(
		context.Background(),
	)
	defer stop()

	jobCtx, cancelJob := context.WithTimeout(
		workerCtx,
		time.Minute,
	)
	defer cancelJob()

	workCtx, release, admitted :=
		controller.BeginContext(jobCtx)

	if !admitted {
		t.Fatal("execution rejected")
	}

	defer release()

	if _, ok := controller.BlockAndCancel(
		availabilityGaming,
	); !ok {
		t.Fatal("protection request rejected")
	}

	if workCtx.Err() != context.Canceled {
		t.Fatal("execution was not cancelled")
	}

	if jobCtx.Err() != nil {
		t.Fatal("result context was cancelled")
	}

	if workerCtx.Err() != nil {
		t.Fatal("worker lifecycle was cancelled")
	}

	if controller.Snapshot().Active != 1 {
		t.Fatal("lease released before cleanup")
	}

	release()

	if controller.Snapshot().Active != 0 {
		t.Fatal("execution lease leaked")
	}
}

func TestAvailabilityExecutionWorkerShutdown(t *testing.T) {

	controller := newAvailabilityController()

	workerCtx, stop := context.WithCancel(
		context.Background(),
	)

	defer stop()

	workCtx, release, admitted :=
		controller.BeginContext(workerCtx)

	if !admitted {
		t.Fatal("execution rejected")
	}

	defer release()

	stop()

	if workCtx.Err() != context.Canceled {
		t.Fatal("worker shutdown did not propagate")
	}
}

func TestAvailabilityExecutionDeadline(t *testing.T) {

	controller := newAvailabilityController()

	parent, cancel := context.WithDeadline(
		context.Background(),
		time.Now().Add(time.Minute),
	)

	defer cancel()

	workCtx, release, admitted :=
		controller.BeginContext(parent)

	if !admitted {
		t.Fatal("execution rejected")
	}

	defer release()

	expected, _ := parent.Deadline()
	actual, exists := workCtx.Deadline()

	if !exists || !actual.Equal(expected) {
		t.Fatal("execution deadline not preserved")
	}
}
