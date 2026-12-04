package main

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestAvailabilityCancellationIsolation(t *testing.T) {

	c := newAvailabilityController()

	parent, stop := context.WithCancel(
		context.Background(),
	)

	defer stop()

	execution, release, ok := c.BeginContext(parent)

	if !ok {
		t.Fatal("execution rejected")
	}

	defer release()

	count, blocked := c.BlockAndCancel(
		availabilityGaming,
	)

	if !blocked || count != 1 {
		t.Fatalf(
			"unexpected cancellation: %d %t",
			count,
			blocked,
		)
	}

	if execution.Err() != context.Canceled {
		t.Fatal("execution was not cancelled")
	}

	if parent.Err() != nil {
		t.Fatal("parent context was cancelled")
	}

	if c.Accepting() {
		t.Fatal("admission remained open")
	}

	if c.Snapshot().Active != 1 {
		t.Fatal("lease released before execution cleanup")
	}

	release()

	if c.Snapshot().Active != 0 {
		t.Fatal("execution lease leaked")
	}
}

func TestAvailabilityGracefulDrainContext(t *testing.T) {

	c := newAvailabilityController()

	execution, release, ok := c.BeginContext(
		context.Background(),
	)

	if !ok {
		t.Fatal("execution rejected")
	}

	defer release()

	c.SetBlock(availabilityManualPause, true)

	if execution.Err() != nil {
		t.Fatal("graceful pause cancelled active execution")
	}

	if c.Snapshot().State != "draining" {
		t.Fatal("expected draining state")
	}

	if _, _, ok := c.BeginContext(
		context.Background(),
	); ok {
		t.Fatal("new execution admitted during drain")
	}

	release()

	if c.Snapshot().State != "paused" {
		t.Fatal("expected paused state")
	}
}

func TestAvailabilityCancellationPreservesBlocks(t *testing.T) {

	c := newAvailabilityController()

	c.SetBlock(availabilityManualPause, true)

	if _, ok := c.BlockAndCancel(
		availabilityGaming,
	); !ok {
		t.Fatal("gaming protection rejected")
	}

	c.SetBlock(availabilityGaming, false)

	if c.Accepting() {
		t.Fatal("gaming resume cleared manual pause")
	}

	c.SetBlock(availabilityManualPause, false)

	if !c.Accepting() {
		t.Fatal("failed to resume")
	}
}

func TestAvailabilityCancellationInvalidReason(t *testing.T) {

	c := newAvailabilityController()

	execution, release, ok := c.BeginContext(
		context.Background(),
	)

	if !ok {
		t.Fatal("execution rejected")
	}

	defer release()

	if _, ok := c.BlockAndCancel(
		"invalid_reason",
	); ok {
		t.Fatal("invalid cancellation reason accepted")
	}

	if execution.Err() != nil || !c.Accepting() {
		t.Fatal("invalid reason changed controller state")
	}
}

func TestAvailabilityCancelledParent(t *testing.T) {

	c := newAvailabilityController()

	parent, cancel := context.WithCancel(
		context.Background(),
	)

	cancel()

	if _, _, ok := c.BeginContext(parent); ok {
		t.Fatal("cancelled parent admitted")
	}

	if c.Snapshot().Active != 0 {
		t.Fatal("unexpected active lease")
	}
}

func TestAvailabilityCancellationConcurrent(t *testing.T) {

	c := newAvailabilityController()

	const executions = 100

	var wg sync.WaitGroup

	admitted := make(chan struct{}, executions)

	for i := 0; i < executions; i++ {

		wg.Add(1)

		go func() {
			defer wg.Done()

			ctx, release, ok := c.BeginContext(
				context.Background(),
			)

			if !ok {
				t.Error("initial admission rejected")
				admitted <- struct{}{}
				return
			}

			defer release()

			admitted <- struct{}{}

			select {
			case <-ctx.Done():

			case <-time.After(5 * time.Second):
				t.Error("execution cancellation timed out")
			}
		}()
	}

	for i := 0; i < executions; i++ {
		<-admitted
	}

	count, ok := c.BlockAndCancel(
		availabilityGaming,
	)

	if !ok || count != executions {
		t.Errorf(
			"unexpected cancellation count: %d",
			count,
		)
	}

	wg.Wait()

	if c.Snapshot().Active != 0 {
		t.Fatal("active executions leaked")
	}

	if c.Accepting() {
		t.Fatal("protection block disappeared")
	}
}

func TestAvailabilityCancellationTerminalShutdown(t *testing.T) {

	c := newAvailabilityController()

	ctx, release, ok := c.BeginContext(
		context.Background(),
	)

	if !ok {
		t.Fatal("execution rejected")
	}

	defer release()

	c.SetBlock(availabilityShutdown, true)

	count, ok := c.BlockAndCancel(
		availabilityShutdown,
	)

	if !ok || count != 1 {
		t.Fatal("shutdown cancellation failed")
	}

	if ctx.Err() != context.Canceled {
		t.Fatal("shutdown did not cancel execution")
	}

	release()

	if c.SetBlock(availabilityShutdown, false) {
		t.Fatal("terminal shutdown cleared")
	}

	if c.Accepting() {
		t.Fatal("shutdown resumed admission")
	}
}
