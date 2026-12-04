package main

import (
	"ai-cluster/ipc"
	"context"
	"testing"
)

func TestDesktopIPCInjectedController(t *testing.T) {
	c := newAvailabilityController()

	handler := &ipcWorkerHandler{
		availability: c,
	}

	ctx := context.Background()

	result, failure := handler.Handle(
		ctx,
		ipc.MethodPauseWorker,
		nil,
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	status := result.(ipc.ManagementResult)

	if !status.Accepted ||
		status.Availability.Accepting ||
		c.Accepting() {

		t.Fatal("pause did not use injected controller")
	}

	result, failure = handler.Handle(
		ctx,
		ipc.MethodResumeWorker,
		nil,
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	status = result.(ipc.ManagementResult)

	if !status.Accepted || !c.Accepting() {
		t.Fatal("resume did not use injected controller")
	}
}

func TestDesktopIPCInjectedShutdownCannotResume(
	t *testing.T,
) {
	c := newAvailabilityController()

	handler := &ipcWorkerHandler{
		availability: c,
	}

	c.SetBlock(availabilityShutdown, true)

	result, failure := handler.Handle(
		context.Background(),
		ipc.MethodResumeWorker,
		nil,
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	status := result.(ipc.ManagementResult)

	if status.Accepted ||
		status.Availability.Accepting ||
		c.Accepting() {

		t.Fatal("resume bypassed terminal shutdown")
	}

	if status.Availability.State != "stopping" {
		t.Fatal("incorrect terminal state")
	}
}

func TestDesktopIPCIndependentControllers(
	t *testing.T,
) {
	first := newAvailabilityController()
	second := newAvailabilityController()

	a := &ipcWorkerHandler{
		availability: first,
	}

	b := &ipcWorkerHandler{
		availability: second,
	}

	ctx := context.Background()

	_, failure := a.Handle(
		ctx,
		ipc.MethodPauseWorker,
		nil,
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	result, failure := b.Handle(
		ctx,
		ipc.MethodGetAvailability,
		nil,
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	status := result.(ipc.AvailabilityStatus)

	if first.Accepting() ||
		!second.Accepting() ||
		!status.Accepting {

		t.Fatal("independent controller state leaked")
	}
}

func TestDesktopIPCControllerCompatibility(
	t *testing.T,
) {
	handler := &ipcWorkerHandler{}

	if handler.availabilityController() != workerAvailability {
		t.Fatal("legacy controller fallback unavailable")
	}
}
