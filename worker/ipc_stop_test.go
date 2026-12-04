package main

import (
	"ai-cluster/ipc"
	"ai-cluster/lifecycle"
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func newStopTestHandler() (
	*ipcWorkerHandler,
	*availabilityController,
	context.Context,
	context.CancelFunc,
) {
	ctx, cancel := context.WithCancel(
		context.Background(),
	)

	c := newAvailabilityController()
	c.enableResourceDrain()

	handler := &ipcWorkerHandler{
		availability: c,

		stopController: &workerStopController{
			availability: c,
			stop:         cancel,
		},
	}

	return handler, c, ctx, cancel
}

func TestDesktopStopAcknowledgementOrdering(t *testing.T) {
	h, c, ctx, cancel := newStopTestHandler()
	defer cancel()

	execution, release, ok := c.BeginContext(ctx)

	if !ok {
		t.Fatal("execution rejected")
	}

	defer release()

	result, failure := h.Handle(
		ctx, ipc.MethodStopWorker, nil,
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	status := result.(ipc.ManagementResult)

	if !status.Accepted ||
		status.Availability.Accepting ||
		status.Availability.State != "stopping" {

		t.Fatalf("unexpected stop response: %+v", status)
	}

	if ctx.Err() != nil || execution.Err() != nil {
		t.Fatal("execution cancelled before acknowledgement")
	}

	if _, ok := c.Begin(); ok {
		t.Fatal("new execution admitted during shutdown")
	}

	h.AfterResponse(ctx, ipc.MethodStopWorker)

	if ctx.Err() != context.Canceled ||
		execution.Err() != context.Canceled {

		t.Fatal("cooperative cancellation did not propagate")
	}
}

func TestDesktopStopResponseFailure(t *testing.T) {
	h, c, ctx, cancel := newStopTestHandler()
	defer cancel()

	_, failure := h.Handle(
		ctx, ipc.MethodStopWorker, nil,
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	h.AfterResponseFailure(ctx, ipc.MethodStopWorker)

	if ctx.Err() != context.Canceled || c.Accepting() {
		t.Fatal("shutdown remained incomplete")
	}
}

func TestDesktopStopRejectsUnexpectedParameters(t *testing.T) {
	h, c, ctx, cancel := newStopTestHandler()
	defer cancel()

	for _, raw := range []string{
		`{"force":true}`,
		`{"command":"exit"}`,
		`[]`,
		`true`,
	} {
		_, failure := h.Handle(
			ctx,
			ipc.MethodStopWorker,
			json.RawMessage(raw),
		)

		if failure == nil ||
			failure.Code != ipc.ErrCodeInvalidParams {

			t.Fatalf("invalid parameters accepted: %s", raw)
		}
	}

	if !c.Accepting() || ctx.Err() != nil {
		t.Fatal("invalid stop changed Worker lifecycle")
	}
}

func TestDesktopStopUnrelatedResponse(t *testing.T) {
	h, c, ctx, cancel := newStopTestHandler()
	defer cancel()

	h.AfterResponse(ctx, ipc.MethodGetAvailability)
	h.AfterResponseFailure(ctx, ipc.MethodGetWorkerStatus)
	h.AfterResponse(ctx, ipc.MethodStopWorker)

	if ctx.Err() != nil || !c.Accepting() {
		t.Fatal("unrelated response stopped Worker")
	}
}

func TestDesktopStopCannotResume(t *testing.T) {
	h, c, ctx, cancel := newStopTestHandler()
	defer cancel()

	_, failure := h.Handle(
		ctx, ipc.MethodStopWorker, nil,
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	result, failure := h.Handle(
		ctx, ipc.MethodResumeWorker, nil,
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
		t.Fatal("incorrect terminal shutdown state")
	}
}

func TestDesktopStopControllerMismatch(t *testing.T) {
	h, c, ctx, cancel := newStopTestHandler()
	defer cancel()

	other := newAvailabilityController()

	h.availability = other

	_, failure := h.Handle(
		ctx, ipc.MethodStopWorker, nil,
	)

	if failure == nil ||
		failure.Code != ipc.ErrCodeInternal {

		t.Fatal("mismatched lifecycle controller accepted")
	}

	if !c.Accepting() ||
		!other.Accepting() ||
		ctx.Err() != nil {

		t.Fatal("controller mismatch modified state")
	}
}

func TestDesktopStopMissingLifecycle(t *testing.T) {
	h, c, ctx, cancel := newStopTestHandler()
	defer cancel()

	h.stopController = nil

	_, failure := h.Handle(
		ctx, ipc.MethodStopWorker, nil,
	)

	if failure == nil ||
		failure.Code != ipc.ErrCodeInternal {

		t.Fatal("missing lifecycle accepted")
	}

	if !c.Accepting() || ctx.Err() != nil {
		t.Fatal("invalid lifecycle modified state")
	}
}

func TestDesktopStopConcurrentIdempotence(t *testing.T) {
	c := newAvailabilityController()

	var stopped atomic.Int32

	controller := &workerStopController{
		availability: c,

		stop: func() {
			stopped.Add(1)
		},
	}

	var requests sync.WaitGroup

	for i := 0; i < 64; i++ {
		requests.Add(1)

		go func() {
			defer requests.Done()

			if !controller.request() {
				t.Error("valid stop rejected")
			}
		}()
	}

	requests.Wait()

	if stopped.Load() != 0 {
		t.Fatal("stop executed before acknowledgement")
	}

	var completions sync.WaitGroup

	for i := 0; i < 64; i++ {
		completions.Add(1)

		go func() {
			defer completions.Done()
			controller.finish()
		}()
	}

	completions.Wait()

	if stopped.Load() != 1 {
		t.Fatalf(
			"unexpected stop count: %d",
			stopped.Load(),
		)
	}

	if c.Accepting() {
		t.Fatal("terminal admission remained open")
	}
}

func TestDesktopStopPersistsIntentBeforeResponse(
	t *testing.T,
) {
	h, c, ctx, cancel := newStopTestHandler()
	defer cancel()

	root := t.TempDir()

	store, err := lifecycle.NewIntentStore(
		root,
		"https://fixture.invalid",
		"stable",
	)

	if err != nil {
		t.Fatal(err)
	}

	h.stopController.persistStop = func() error {
		return store.SetStopped(true)
	}

	result, failure := h.Handle(
		ctx,
		ipc.MethodStopWorker,
		nil,
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	status := result.(ipc.ManagementResult)

	if !status.Accepted || c.Accepting() {
		t.Fatal("persistent stop request rejected")
	}

	reopened, err := lifecycle.NewIntentStore(
		root,
		"https://fixture.invalid",
		"stable",
	)

	if err != nil {
		t.Fatal(err)
	}

	allowed, err := reopened.MayStart()

	if err != nil || allowed {
		t.Fatal("stop intent was not persisted")
	}

	if ctx.Err() != nil {
		t.Fatal("context cancelled before response")
	}

	h.AfterResponse(
		ctx,
		ipc.MethodStopWorker,
	)

	if ctx.Err() != context.Canceled {
		t.Fatal("persistent stop did not finish")
	}
}

func TestDesktopStopPersistenceFailure(
	t *testing.T,
) {
	h, c, ctx, cancel := newStopTestHandler()
	defer cancel()

	h.stopController.persistStop = func() error {
		return errors.New(
			"simulated lifecycle storage failure",
		)
	}

	result, failure := h.Handle(
		ctx,
		ipc.MethodStopWorker,
		nil,
	)

	if failure != nil {
		t.Fatal(failure.Message)
	}

	status := result.(ipc.ManagementResult)

	if status.Accepted {
		t.Fatal("stop accepted without persistence")
	}

	h.AfterResponse(
		ctx,
		ipc.MethodStopWorker,
	)

	h.AfterResponseFailure(
		ctx,
		ipc.MethodStopWorker,
	)

	if ctx.Err() != nil || !c.Accepting() {
		t.Fatal("failed persistence stopped Worker")
	}
}

func TestDesktopStopPersistenceIdempotent(
	t *testing.T,
) {
	h, _, ctx, cancel := newStopTestHandler()
	defer cancel()

	var writes atomic.Int32

	h.stopController.persistStop = func() error {
		writes.Add(1)
		return nil
	}

	var group sync.WaitGroup

	for i := 0; i < 64; i++ {

		group.Add(1)

		go func() {
			defer group.Done()

			if !h.stopController.request() {
				t.Error("stop request rejected")
			}
		}()
	}

	group.Wait()

	if writes.Load() != 1 {
		t.Fatalf(
			"unexpected persistence writes: %d",
			writes.Load(),
		)
	}

	h.stopController.finish()

	if ctx.Err() != context.Canceled {
		t.Fatal("persistent stop did not cancel Worker context")
	}
}
