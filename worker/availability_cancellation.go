package main

import (
	"context"
	"sync"
	"time"
)

// BeginContext atomically admits and registers an execution.
// Cancelling the execution does not cancel its parent.
func (c *availabilityController) BeginContext(
	parent context.Context,
) (context.Context, func(), bool) {

	if parent == nil || parent.Err() != nil {
		return nil, nil, false
	}

	c.mu.Lock()

	if c.stopping ||
		c.drainPending ||
		len(c.blocks) != 0 ||
		parent.Err() != nil {

		c.mu.Unlock()
		return nil, nil, false
	}

	if c.cancellations == nil {
		c.cancellations = make(
			map[uint64]context.CancelFunc,
		)
	}

	execution, cancel := context.WithCancel(parent)

	c.nextLeaseID++
	id := c.nextLeaseID

	c.cancellations[id] = cancel

	c.active++
	c.changedAt = time.Now().UTC()

	c.mu.Unlock()

	var once sync.Once

	release := func() {
		once.Do(func() {
			cancel()

			c.mu.Lock()
			defer c.mu.Unlock()

			delete(c.cancellations, id)

			c.active--
			c.changedAt = time.Now().UTC()
		})
	}

	return execution, release, true
}

// BlockAndCancel atomically prevents new admissions and captures
// all currently admitted executions for cancellation.
//
// Cancellation does not release admission leases.
// Executions remain active until their cleanup is complete.
func (c *availabilityController) BlockAndCancel(
	reason availabilityReason,
) (int, bool) {

	c.mu.Lock()

	if !validAvailabilityReason(reason) {
		c.mu.Unlock()
		return 0, false
	}

	if c.stopping {
		if reason != availabilityShutdown {
			c.mu.Unlock()
			return 0, false
		}
	} else if !c.setBlockLocked(reason, true) {
		c.mu.Unlock()
		return 0, false
	}

	cancellations := make(
		[]context.CancelFunc,
		0,
		len(c.cancellations),
	)

	for _, cancel := range c.cancellations {
		cancellations = append(cancellations, cancel)
	}

	c.mu.Unlock()

	for _, cancel := range cancellations {
		cancel()
	}

	return len(cancellations), true
}
