package main

import (
	"ai-cluster/protocol"
	"context"
	"log"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

var runtimeRecoveryComplete atomic.Bool

type runtimeHealthState struct {
	ID         string
	Ready      bool
	Version    string
	MeasuredAt time.Time
}

var runtimeHealth struct {
	sync.RWMutex
	State runtimeHealthState
}

func setRuntimeHealth(state runtimeHealthState) {
	runtimeHealth.Lock()
	defer runtimeHealth.Unlock()

	runtimeHealth.State = state
}

func snapshotRuntimeHealth() runtimeHealthState {
	runtimeHealth.RLock()
	defer runtimeHealth.RUnlock()

	state := runtimeHealth.State

	if state.MeasuredAt.IsZero() ||
		time.Since(state.MeasuredAt) >
			10*time.Minute {
		return runtimeHealthState{}
	}

	return state
}

func refreshRuntimeHealth(
	ctx context.Context,
	dataDir string,
) {

	for !maintenanceGate.TryLock() {

		timer := time.NewTimer(time.Second)

		select {
		case <-ctx.Done():
			timer.Stop()
			return

		case <-timer.C:
		}
	}

	defer func() {
		if ctx.Err() == nil {
			runtimeRecoveryComplete.Store(true)
		}
	}()

	defer maintenanceGate.Unlock()

	registry, err := readRuntimeRegistry(dataDir)

	if err != nil {

		setRuntimeHealth(runtimeHealthState{})
		pruneInstalledRuntimeHealth(nil)

		if !os.IsNotExist(err) {
			log.Printf("Runtime registry: %v", err)
		}

		return
	}

	candidates := append(
		[]string{registry.RuntimeID},
		registry.InstalledRuntimeIDs...,
	)

	seen := make(map[string]bool)
	authorized := make([]string, 0)

	for _, id := range candidates {

		if id == "" || seen[id] {
			continue
		}

		seen[id] = true

		if ctx.Err() != nil {
			return
		}

		probeCtx, cancel := context.WithTimeout(
			ctx,
			3*time.Minute,
		)

		distribution, directory, err :=
			loadInstalledRuntimeRegistry(
				probeCtx,
				dataDir,
				id,
			)

		if err != nil {

			cancel()

			if id == registry.RuntimeID {
				setRuntimeHealth(runtimeHealthState{})
			}

			log.Printf(
				"Runtime authorization failed: %s | %v",
				id, err,
			)

			continue
		}

		authorized = append(authorized, id)

		result, err := probeInstalledRuntime(
			probeCtx,
			directory,
			distribution,
		)

		cancel()

		state := protocol.InstalledRuntimeTelemetry{
			ID:         distribution.ID,
			Backend:    distribution.Backend,
			Version:    distribution.Version,
			Ready:      err == nil && result.Ready,
			MeasuredAt: time.Now().UTC(),
		}

		setInstalledRuntimeHealth(state)

		if id == registry.RuntimeID {

			if state.Ready {

				setRuntimeHealth(runtimeHealthState{
					ID:         state.ID,
					Ready:      true,
					Version:    state.Version,
					MeasuredAt: state.MeasuredAt,
				})

			} else {

				setRuntimeHealth(runtimeHealthState{})
			}
		}

		if !state.Ready {

			log.Printf(
				"Runtime health check failed: %s | %v",
				id, err,
			)

			continue
		}

		log.Printf(
			"Runtime health verified: %s | Backend: %s | Devices: %d",
			id,
			distribution.Backend,
			len(result.Devices),
		)
	}

	pruneInstalledRuntimeHealth(authorized)
}
