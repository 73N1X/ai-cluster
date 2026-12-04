package main

import (
	"ai-cluster/ipc"
	"context"
	"encoding/json"
	"testing"
)

func TestDesktopManagementManualPause(t *testing.T) {

	c := newAvailabilityController()
	c.enableResourceDrain()

	ctx := context.Background()

	execution, release, ok := c.BeginContext(ctx)

	if !ok {
		t.Fatal("execution admission failed")
	}

	defer release()

	result, failure := handleDesktopManagement(
		ctx,
		c,
		ipc.MethodPauseWorker,
		nil,
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	pause := result.(ipc.ManagementResult)

	if !pause.Accepted ||
		pause.Availability.Accepting ||
		pause.Availability.State != "draining" {

		t.Fatalf("unexpected pause response: %+v", pause)
	}

	if execution.Err() != nil {
		t.Fatal("graceful pause cancelled execution")
	}

	release()

	result, failure = handleDesktopManagement(
		ctx,
		c,
		ipc.MethodResumeWorker,
		nil,
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	resume := result.(ipc.ManagementResult)

	if !resume.Accepted ||
		resume.Availability.Accepting ||
		!resume.Availability.DrainPending {

		t.Fatal("resume bypassed resource cleanup")
	}
}

func TestDesktopManagementGamingCancellation(t *testing.T) {

	c := newAvailabilityController()

	ctx := context.Background()

	execution, release, ok := c.BeginContext(ctx)

	if !ok {
		t.Fatal("execution admission failed")
	}

	defer release()

	result, failure := handleDesktopManagement(
		ctx,
		c,
		ipc.MethodSetGamingMode,
		json.RawMessage(`{"enabled":true}`),
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	status := result.(ipc.ManagementResult)

	if !status.Accepted ||
		status.CancelledExecutions != 1 ||
		execution.Err() != context.Canceled {

		t.Fatal("gaming cancellation failed")
	}

	if ctx.Err() != nil {
		t.Fatal("parent context cancelled")
	}
}

func TestDesktopManagementIndependentGamingModes(t *testing.T) {

	c := newAvailabilityController()

	c.SetBlock(availabilityGaming, true)
	c.SetBlock(availabilityManualPause, true)

	ctx := context.Background()

	_, failure := handleDesktopManagement(
		ctx,
		c,
		ipc.MethodSetGamingMode,
		json.RawMessage(`{"enabled":true}`),
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	_, failure = handleDesktopManagement(
		ctx,
		c,
		ipc.MethodSetGamingMode,
		json.RawMessage(`{"enabled":false}`),
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	if c.Accepting() {
		t.Fatal("manual gaming mode cleared other blocks")
	}

	snapshot := c.Snapshot()

	if len(snapshot.Blocks) != 2 {
		t.Fatalf("unexpected blocks: %+v", snapshot)
	}

	c.SetBlock(availabilityGaming, false)

	if c.Accepting() {
		t.Fatal("automatic gaming cleared manual pause")
	}
}

func TestDesktopManagementEmergencyCancellation(t *testing.T) {

	c := newAvailabilityController()

	ctx := context.Background()

	execution, release, ok := c.BeginContext(ctx)

	if !ok {
		t.Fatal("execution admission failed")
	}

	defer release()

	result, failure := handleDesktopManagement(
		ctx,
		c,
		ipc.MethodCancelActiveJobs,
		nil,
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	status := result.(ipc.ManagementResult)

	if !status.Accepted ||
		status.CancelledExecutions != 1 ||
		execution.Err() != context.Canceled {

		t.Fatal("emergency cancellation failed")
	}

	release()

	if c.Snapshot().State != "paused" {
		t.Fatal("worker resumed after cancellation")
	}
}

func TestDesktopManagementInvalidParameters(t *testing.T) {

	c := newAvailabilityController()

	invalid := []string{
		``,
		`null`,
		`{}`,
		`[]`,
		`{"enabled":null}`,
		`{"enabled":1}`,
		`{"enabled":"true"}`,
		`{"enabled":true,"unknown":false}`,
		`{"enabled":true,"enabled":false}`,
		`{"enabled":true} {}`,
	}

	for _, raw := range invalid {

		_, failure := handleDesktopManagement(
			context.Background(),
			c,
			ipc.MethodSetGamingMode,
			json.RawMessage(raw),
		)

		if failure == nil ||
			failure.Code != ipc.ErrCodeInvalidParams {

			t.Fatalf("invalid parameters accepted: %q", raw)
		}
	}

	_, failure := handleDesktopManagement(
		context.Background(),
		c,
		ipc.MethodPauseWorker,
		json.RawMessage(`{"force":true}`),
	)

	if failure == nil {
		t.Fatal("unknown pause parameter accepted")
	}

	if !c.Accepting() {
		t.Fatal("invalid request changed worker state")
	}
}

func TestDesktopManagementShutdownCannotResume(t *testing.T) {

	c := newAvailabilityController()

	c.SetBlock(availabilityShutdown, true)

	result, failure := handleDesktopManagement(
		context.Background(),
		c,
		ipc.MethodResumeWorker,
		nil,
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	status := result.(ipc.ManagementResult)

	if status.Accepted || status.Availability.Accepting {
		t.Fatal("terminal shutdown bypassed")
	}
}

func TestDesktopManagementAvailabilitySnapshot(t *testing.T) {

	c := newAvailabilityController()

	c.SetBlock(availabilityThermal, true)

	result, failure := handleDesktopManagement(
		context.Background(),
		c,
		ipc.MethodGetAvailability,
		nil,
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	status := result.(ipc.AvailabilityStatus)

	if status.Accepting ||
		len(status.Blocks) != 1 ||
		status.Blocks[0].Reason != "thermal" {

		t.Fatalf("unexpected availability: %+v", status)
	}

	status.Blocks[0].Reason = "modified"

	if desktopAvailabilityStatus(c).Blocks[0].Reason != "thermal" {
		t.Fatal("IPC snapshot modified controller")
	}
}
