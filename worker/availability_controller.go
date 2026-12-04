package main

import (
	"context"
	"sort"
	"sync"
	"time"
)

type availabilityReason string

const (
	availabilityManualPause       availabilityReason = "manual_pause"
	availabilityGaming            availabilityReason = "gaming"
	availabilityManualGaming      availabilityReason = "manual_gaming"
	availabilityExternalGPU       availabilityReason = "external_gpu"
	availabilityThermal           availabilityReason = "thermal"
	availabilityBattery           availabilityReason = "battery"
	availabilitySchedule          availabilityReason = "schedule"
	availabilityIdlePolicy        availabilityReason = "idle_policy"
	availabilityMaintenance       availabilityReason = "maintenance"
	availabilityShutdown          availabilityReason = "shutdown"
	availabilityElasticQuarantine availabilityReason = "elastic_quarantine"
)

func validAvailabilityReason(r availabilityReason) bool {
	switch r {
	case availabilityManualPause,
		availabilityGaming,
		availabilityManualGaming,
		availabilityExternalGPU,
		availabilityThermal,
		availabilityBattery,
		availabilitySchedule,
		availabilityIdlePolicy,
		availabilityMaintenance,
		availabilityElasticQuarantine,
		availabilityShutdown:
		return true
	default:
		return false
	}
}

type availabilityBlock struct {
	Reason availabilityReason `json:"reason"`
	Since  time.Time          `json:"since"`
}

type availabilitySnapshot struct {
	Accepting bool                `json:"accepting"`
	State     string              `json:"state"`
	Active    int                 `json:"active"`
	Blocks    []availabilityBlock `json:"blocks"`
	ChangedAt time.Time           `json:"changed_at"`

	DrainPending     bool      `json:"drain_pending"`
	DrainError       string    `json:"drain_error,omitempty"`
	DrainCompletedAt time.Time `json:"drain_completed_at,omitempty"`
}

type availabilityController struct {
	mu sync.Mutex

	blocks map[availabilityReason]time.Time

	active int

	nextLeaseID   uint64
	cancellations map[uint64]context.CancelFunc

	stopping bool

	drainEnabled     bool
	drainPending     bool
	drainGeneration  uint64
	drainError       string
	drainCompletedAt time.Time

	changedAt time.Time
}

func newAvailabilityController() *availabilityController {
	return &availabilityController{
		blocks:    make(map[availabilityReason]time.Time),
		changedAt: time.Now().UTC(),
	}
}

// Each policy owns its own reason.
// Clearing one reason cannot clear another.
func (c *availabilityController) SetBlock(
	reason availabilityReason,
	enabled bool,
) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.setBlockLocked(reason, enabled)
}

// Caller must hold c.mu.
func (c *availabilityController) setBlockLocked(
	reason availabilityReason,
	enabled bool,
) bool {
	if !validAvailabilityReason(reason) {
		return false
	}

	if c.stopping {
		return false
	}

	now := time.Now().UTC()

	if reason == availabilityShutdown {
		if !enabled {
			return false
		}

		c.stopping = true
		c.blocks[reason] = now
		c.changedAt = now
		return true
	}

	_, exists := c.blocks[reason]

	if enabled == exists {
		return true
	}

	if enabled {
		c.blocks[reason] = now

		if c.drainEnabled {
			c.drainPending = true
			c.drainGeneration++
			c.drainError = ""
			c.drainCompletedAt = time.Time{}
		}

	} else {
		delete(c.blocks, reason)
	}

	c.changedAt = now

	return true
}

func (c *availabilityController) Accepting() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	return !c.stopping &&
		!c.drainPending &&
		len(c.blocks) == 0
}

// Admission and policy changes share the same lock.
// Every admitted execution must release its lease.
func (c *availabilityController) Begin() (func(), bool) {
	_, release, ok := c.BeginContext(context.Background())
	return release, ok
}

func (c *availabilityController) Snapshot() availabilitySnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()

	result := availabilitySnapshot{
		Accepting: !c.stopping &&
			!c.drainPending &&
			len(c.blocks) == 0,
		Active:           c.active,
		Blocks:           make([]availabilityBlock, 0, len(c.blocks)),
		ChangedAt:        c.changedAt,
		DrainPending:     c.drainPending,
		DrainError:       c.drainError,
		DrainCompletedAt: c.drainCompletedAt,
	}

	for reason, since := range c.blocks {
		result.Blocks = append(result.Blocks, availabilityBlock{
			Reason: reason,
			Since:  since,
		})
	}

	sort.Slice(result.Blocks, func(i, j int) bool {
		return result.Blocks[i].Reason < result.Blocks[j].Reason
	})

	switch {
	case c.stopping:
		result.State = "stopping"

	case result.Accepting && c.active > 0:
		result.State = "computing"

	case result.Accepting:
		result.State = "available"

	case c.active > 0:
		result.State = "draining"

	case c.drainPending && c.drainError != "":
		result.State = "drain_failed"

	case c.drainPending:
		result.State = "releasing"

	case c.blocks[availabilityMaintenance] != (time.Time{}):
		result.State = "maintenance"

	case c.blocks[availabilityManualPause] != (time.Time{}):
		result.State = "paused"

	default:
		result.State = "protected"
	}

	return result
}

var workerAvailability = newAvailabilityController()
