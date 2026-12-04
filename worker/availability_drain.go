package main

import (
	"context"
	"log"
	"sync"
	"time"
)

const availabilityDrainInterval = 250 * time.Millisecond

func (c *availabilityController) enableResourceDrain() {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.drainEnabled {
		return
	}

	c.drainEnabled = true

	if len(c.blocks) != 0 && !c.stopping {
		c.drainPending = true
		c.drainGeneration++
		c.drainCompletedAt = time.Time{}
		c.changedAt = time.Now().UTC()
	}
}

// A cleanup ticket is valid only for its generation.
// New policy restrictions invalidate older tickets.
func (c *availabilityController) resourceDrainTicket() (
	uint64, bool,
) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.drainEnabled ||
		!c.drainPending ||
		c.stopping ||
		c.active != 0 {

		return 0, false
	}

	return c.drainGeneration, true
}

func (c *availabilityController) completeResourceDrain(
	generation uint64,
	err error,
) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.drainPending ||
		c.stopping ||
		c.active != 0 ||
		c.drainGeneration != generation {

		return false
	}

	c.changedAt = time.Now().UTC()

	if err != nil {
		c.drainError = err.Error()

		if len(c.drainError) > 512 {
			c.drainError = c.drainError[:512]
		}

		return true
	}

	c.drainPending = false
	c.drainError = ""
	c.drainCompletedAt = time.Now().UTC()

	return true
}

// Resident engine cleanup requires exclusive maintenance
// ownership and zero admitted resource executions.
func performAvailabilityDrain(
	ctx context.Context,
	controller *availabilityController,
	gate *sync.RWMutex,
	drain func() error,
) bool {

	if ctx.Err() != nil {
		return false
	}

	generation, pending :=
		controller.resourceDrainTicket()

	if !pending {
		return false
	}

	if !gate.TryLock() {
		return false
	}

	defer gate.Unlock()

	current, pending :=
		controller.resourceDrainTicket()

	if ctx.Err() != nil ||
		!pending ||
		current != generation {

		return false
	}

	err := drain()

	if controller.completeResourceDrain(
		generation, err,
	) {

		if err != nil {
			log.Printf(
				"Resource drain failed: %v",
				err,
			)
		} else {
			log.Print(
				"Resource drain: resident engine cleanup confirmed",
			)
		}
	}

	return true
}

func runAvailabilityDrainMonitor(ctx context.Context) {
	ticker := time.NewTicker(
		availabilityDrainInterval,
	)

	defer ticker.Stop()

	var nextAttempt time.Time

	for {
		select {
		case <-ctx.Done():
			return

		case <-ticker.C:

			if time.Now().Before(nextAttempt) {
				continue
			}

			attempted := performAvailabilityDrain(
				ctx,
				workerAvailability,
				&maintenanceGate,
				drainInferenceManagers,
			)

			if attempted &&
				workerAvailability.Snapshot().DrainError != "" {

				nextAttempt = time.Now().Add(
					2 * time.Second,
				)
			}
		}
	}
}
