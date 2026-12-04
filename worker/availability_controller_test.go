package main

import (
	"sync"
	"testing"
)

func TestAvailabilityIndependentBlocks(t *testing.T) {
	c := newAvailabilityController()

	if !c.Accepting() {
		t.Fatal("new controller must accept jobs")
	}

	c.SetBlock(availabilityManualPause, true)
	c.SetBlock(availabilityGaming, true)

	if c.Accepting() {
		t.Fatal("blocked controller accepted jobs")
	}

	c.SetBlock(availabilityGaming, false)

	if c.Accepting() {
		t.Fatal("gaming cleared manual pause")
	}

	snapshot := c.Snapshot()

	if snapshot.State != "paused" || len(snapshot.Blocks) != 1 {
		t.Fatalf("unexpected snapshot: %+v", snapshot)
	}

	c.SetBlock(availabilityManualPause, false)

	if !c.Accepting() {
		t.Fatal("controller failed to resume")
	}
}

func TestAvailabilityDrain(t *testing.T) {
	c := newAvailabilityController()

	release, ok := c.Begin()

	if !ok {
		t.Fatal("initial admission rejected")
	}

	c.SetBlock(availabilityGaming, true)

	if c.Snapshot().State != "draining" {
		t.Fatal("expected draining state")
	}

	if _, ok := c.Begin(); ok {
		t.Fatal("new job admitted while draining")
	}

	release()
	release()

	snapshot := c.Snapshot()

	if snapshot.Active != 0 || snapshot.State != "protected" {
		t.Fatalf("unexpected drained state: %+v", snapshot)
	}

	c.SetBlock(availabilityGaming, false)

	if c.Snapshot().State != "available" {
		t.Fatal("controller failed to recover")
	}
}

func TestAvailabilityTerminalShutdown(t *testing.T) {
	c := newAvailabilityController()

	c.SetBlock(availabilityShutdown, true)

	if c.SetBlock(availabilityShutdown, false) {
		t.Fatal("shutdown was cleared")
	}

	c.SetBlock(availabilityManualPause, false)

	if c.Accepting() {
		t.Fatal("shutdown controller resumed")
	}

	if _, ok := c.Begin(); ok {
		t.Fatal("admission after shutdown")
	}

	if c.Snapshot().State != "stopping" {
		t.Fatal("unexpected shutdown state")
	}
}

func TestAvailabilityInvalidReason(t *testing.T) {
	c := newAvailabilityController()

	if c.SetBlock("invalid_reason", true) {
		t.Fatal("invalid reason accepted")
	}

	if !c.Accepting() {
		t.Fatal("invalid reason changed availability")
	}
}

func TestAvailabilitySnapshotIsolation(t *testing.T) {
	c := newAvailabilityController()

	c.SetBlock(availabilityGaming, true)

	snapshot := c.Snapshot()
	snapshot.Blocks[0].Reason = availabilityManualPause

	next := c.Snapshot()

	if next.Blocks[0].Reason != availabilityGaming {
		t.Fatal("snapshot modified controller state")
	}
}

func TestAvailabilityConcurrentAdmission(t *testing.T) {
	c := newAvailabilityController()

	var wg sync.WaitGroup

	for i := 0; i < 100; i++ {
		wg.Add(2)

		go func() {
			defer wg.Done()

			if release, ok := c.Begin(); ok {
				release()
				release()
			}

			c.Snapshot()
		}()

		go func() {
			defer wg.Done()

			c.SetBlock(availabilityGaming, true)
			c.SetBlock(availabilityGaming, false)
		}()
	}

	wg.Wait()

	if c.Snapshot().Active != 0 {
		t.Fatal("admission lease leaked")
	}

	c.SetBlock(availabilityGaming, true)

	if _, ok := c.Begin(); ok {
		t.Fatal("admitted job after policy block")
	}
}
