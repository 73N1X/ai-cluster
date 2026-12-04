package main

import (
	"ai-cluster/protocol"
	"sort"
	"sync"
	"time"
)

const runtimeHealthInventoryTTL = 10 * time.Minute

var runtimeHealthInventory struct {
	sync.RWMutex

	States map[string]protocol.InstalledRuntimeTelemetry
}

func setInstalledRuntimeHealth(
	state protocol.InstalledRuntimeTelemetry,
) {

	if state.ID == "" {
		return
	}

	runtimeHealthInventory.Lock()
	defer runtimeHealthInventory.Unlock()

	if runtimeHealthInventory.States == nil {

		runtimeHealthInventory.States = make(
			map[string]protocol.InstalledRuntimeTelemetry,
		)
	}

	runtimeHealthInventory.States[state.ID] = state
}

func snapshotInstalledRuntimeHealth() []protocol.InstalledRuntimeTelemetry {

	runtimeHealthInventory.RLock()
	defer runtimeHealthInventory.RUnlock()

	now := time.Now().UTC()

	states := make(
		[]protocol.InstalledRuntimeTelemetry,
		0,
		len(runtimeHealthInventory.States),
	)

	for _, state := range runtimeHealthInventory.States {

		if state.MeasuredAt.IsZero() ||
			state.MeasuredAt.After(now.Add(5*time.Minute)) ||
			now.Sub(state.MeasuredAt) > runtimeHealthInventoryTTL {

			continue
		}

		states = append(states, state)
	}

	sort.Slice(states, func(i, j int) bool {
		return states[i].ID < states[j].ID
	})

	return states
}

func pruneInstalledRuntimeHealth(ids []string) {

	allowed := make(map[string]bool)

	for _, id := range ids {
		allowed[id] = true
	}

	runtimeHealthInventory.Lock()
	defer runtimeHealthInventory.Unlock()

	for id := range runtimeHealthInventory.States {

		if !allowed[id] {
			delete(runtimeHealthInventory.States, id)
		}
	}
}
