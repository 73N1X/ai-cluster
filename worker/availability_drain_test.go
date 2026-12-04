package main

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func newDrainTestController() *availabilityController {
	c := newAvailabilityController()
	c.enableResourceDrain()
	return c
}

func TestAvailabilityResourceDrainBarrier(t *testing.T) {
	c := newDrainTestController()

	c.SetBlock(availabilityGaming, true)

	if !c.Snapshot().DrainPending {
		t.Fatal("resource drain not armed")
	}

	c.SetBlock(availabilityGaming, false)

	if c.Accepting() {
		t.Fatal("resumed before cleanup")
	}

	if _, ok := c.Begin(); ok {
		t.Fatal("admission bypassed drain barrier")
	}

	if _, _, ok := c.BeginContext(
		context.Background(),
	); ok {
		t.Fatal("context admission bypassed drain barrier")
	}

	var gate sync.RWMutex

	called := 0

	if !performAvailabilityDrain(
		context.Background(),
		c,
		&gate,
		func() error {
			called++
			return nil
		},
	) {
		t.Fatal("resource drain was not attempted")
	}

	if called != 1 || !c.Accepting() {
		t.Fatal("cleanup did not restore admission")
	}

	if c.Snapshot().DrainCompletedAt.IsZero() {
		t.Fatal("missing cleanup confirmation")
	}
}

func TestAvailabilityResourceDrainActiveExecution(t *testing.T) {
	c := newDrainTestController()

	release, ok := c.Begin()

	if !ok {
		t.Fatal("execution rejected")
	}

	defer release()

	c.SetBlock(availabilityManualPause, true)

	var gate sync.RWMutex

	if performAvailabilityDrain(
		context.Background(),
		c,
		&gate,
		func() error {
			t.Error("drain started with an active execution")
			return nil
		},
	) {
		t.Fatal("active execution was not respected")
	}

	release()

	if !performAvailabilityDrain(
		context.Background(),
		c,
		&gate,
		func() error { return nil },
	) {
		t.Fatal("drain failed after execution ended")
	}

	snapshot := c.Snapshot()

	if snapshot.DrainPending ||
		snapshot.Accepting ||
		snapshot.State != "paused" {

		t.Fatalf("unexpected state: %+v", snapshot)
	}
}

func TestAvailabilityResourceDrainFailure(t *testing.T) {
	c := newDrainTestController()

	c.SetBlock(availabilityGaming, true)
	c.SetBlock(availabilityGaming, false)

	var gate sync.RWMutex

	performAvailabilityDrain(
		context.Background(),
		c,
		&gate,
		func() error {
			return errors.New(
				"engine termination unconfirmed",
			)
		},
	)

	snapshot := c.Snapshot()

	if snapshot.Accepting ||
		!snapshot.DrainPending ||
		snapshot.State != "drain_failed" ||
		snapshot.DrainError == "" {

		t.Fatalf("cleanup failure lost: %+v", snapshot)
	}

	performAvailabilityDrain(
		context.Background(),
		c,
		&gate,
		func() error { return nil },
	)

	snapshot = c.Snapshot()

	if !snapshot.Accepting ||
		snapshot.DrainPending ||
		snapshot.DrainError != "" {

		t.Fatalf("cleanup retry failed: %+v", snapshot)
	}
}

func TestAvailabilityResourceDrainGeneration(t *testing.T) {
	c := newDrainTestController()

	c.SetBlock(availabilityGaming, true)

	var gate sync.RWMutex

	performAvailabilityDrain(
		context.Background(),
		c,
		&gate,
		func() error {

			c.SetBlock(
				availabilityThermal,
				true,
			)

			return nil
		},
	)

	if !c.Snapshot().DrainPending {
		t.Fatal("stale cleanup cleared newer restriction")
	}

	performAvailabilityDrain(
		context.Background(),
		c,
		&gate,
		func() error { return nil },
	)

	if c.Snapshot().DrainPending {
		t.Fatal("current cleanup not confirmed")
	}

	c.SetBlock(availabilityGaming, false)

	if c.Accepting() {
		t.Fatal("thermal protection cleared")
	}

	c.SetBlock(availabilityThermal, false)

	if !c.Accepting() {
		t.Fatal("controller failed to resume")
	}
}

func TestAvailabilityResourceDrainMaintenanceContention(t *testing.T) {
	c := newDrainTestController()

	c.SetBlock(availabilityGaming, true)

	var gate sync.RWMutex

	gate.RLock()

	attempted := performAvailabilityDrain(
		context.Background(),
		c,
		&gate,
		func() error {
			t.Error("drain bypassed maintenance gate")
			return nil
		},
	)

	gate.RUnlock()

	if attempted {
		t.Fatal("conflicting ownership acquired")
	}

	if !performAvailabilityDrain(
		context.Background(),
		c,
		&gate,
		func() error {

			if gate.TryRLock() {
				gate.RUnlock()
				t.Error("cleanup lacked exclusive ownership")
			}

			return nil
		},
	) {
		t.Fatal("could not acquire released gate")
	}
}

func TestAvailabilityResourceDrainIdempotentBlock(t *testing.T) {
	c := newDrainTestController()

	c.SetBlock(availabilityGaming, true)

	var gate sync.RWMutex

	performAvailabilityDrain(
		context.Background(),
		c,
		&gate,
		func() error { return nil },
	)

	c.SetBlock(availabilityGaming, true)

	if c.Snapshot().DrainPending {
		t.Fatal("unchanged policy triggered duplicate cleanup")
	}
}

func TestAvailabilityResourceDrainShutdown(t *testing.T) {
	c := newDrainTestController()

	c.SetBlock(availabilityGaming, true)
	c.SetBlock(availabilityShutdown, true)

	var gate sync.RWMutex

	if performAvailabilityDrain(
		context.Background(),
		c,
		&gate,
		func() error {
			t.Error("shutdown must own terminal cleanup")
			return nil
		},
	) {
		t.Fatal("drain started after terminal shutdown")
	}

	if c.Accepting() {
		t.Fatal("shutdown reopened admission")
	}
}

func TestAvailabilityResourceDrainNewBlockInvalidatesConfirmation(t *testing.T) {
	c := newDrainTestController()

	var gate sync.RWMutex

	c.SetBlock(availabilityGaming, true)

	performAvailabilityDrain(
		context.Background(),
		c,
		&gate,
		func() error { return nil },
	)

	if c.Snapshot().DrainCompletedAt.IsZero() {
		t.Fatal("missing first cleanup confirmation")
	}

	c.SetBlock(availabilityGaming, false)
	c.SetBlock(availabilityThermal, true)

	snapshot := c.Snapshot()

	if !snapshot.DrainPending ||
		!snapshot.DrainCompletedAt.IsZero() {

		t.Fatal("stale cleanup confirmation remained visible")
	}
}
