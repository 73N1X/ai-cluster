package main

import (
	"context"
	"log"
	"os"
	"sync"
	"time"
)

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
	if !maintenanceGate.TryLock() {
		return
	}

	defer maintenanceGate.Unlock()

	probeCtx, cancel := context.WithTimeout(
		ctx, 3*time.Minute,
	)

	defer cancel()

	distribution, directory, err :=
		loadRuntimeRegistry(probeCtx, dataDir)

	if err != nil {
		setRuntimeHealth(runtimeHealthState{})

		if !os.IsNotExist(err) {
			log.Printf("Runtime registry: %v", err)
		}

		return
	}

	result, err := probeInstalledRuntime(
		probeCtx,
		directory,
		distribution,
	)

	if err != nil || !result.Ready {
		setRuntimeHealth(runtimeHealthState{})

		log.Printf(
			"Runtime health check failed: %v",
			err,
		)

		return
	}

	setRuntimeHealth(runtimeHealthState{
		ID:         distribution.ID,
		Ready:      true,
		Version:    distribution.Version,
		MeasuredAt: time.Now().UTC(),
	})

	log.Printf(
		"Runtime health verified: %s | CUDA devices: %d",
		distribution.ID,
		len(result.Devices),
	)
}
