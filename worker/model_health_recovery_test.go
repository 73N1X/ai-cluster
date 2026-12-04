package main

import (
	"context"
	"testing"
	"time"
)

func TestModelRecoveryIntervals(t *testing.T) {

	if modelHealthInterval(false) != 5*time.Second {
		t.Fatal("Incorrect initial recovery retry interval")
	}

	if modelHealthInterval(true) != 10*time.Minute {
		t.Fatal("Incorrect periodic health interval")
	}
}

func TestModelRecoveryWaitsForMaintenance(t *testing.T) {

	previous := modelRecoveryComplete.Load()
	modelRecoveryComplete.Store(false)

	modelHealth.Lock()
	previousModels := modelHealth.Models
	modelHealth.Unlock()

	t.Cleanup(func() {
		modelRecoveryComplete.Store(previous)

		modelHealth.Lock()
		modelHealth.Models = previousModels
		modelHealth.Unlock()
	})

	directory := t.TempDir()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)

	defer cancel()

	maintenanceGate.Lock()

	locked := true

	defer func() {
		if locked {
			maintenanceGate.Unlock()
		}
	}()

	done := make(chan struct{})

	go func() {
		defer close(done)
		refreshModelHealth(ctx, directory)
	}()

	select {
	case <-done:
		t.Fatal("Recovery abandoned while maintenance was busy")

	case <-time.After(100 * time.Millisecond):
	}

	maintenanceGate.Unlock()
	locked = false

	select {
	case <-done:

	case <-ctx.Done():
		t.Fatal("Recovery did not resume")
	}

	if !modelRecoveryComplete.Load() {
		t.Fatal("Initial model recovery did not complete")
	}
}

func TestModelRecoveryLockCancellation(t *testing.T) {

	previous := modelRecoveryComplete.Load()
	modelRecoveryComplete.Store(false)

	defer modelRecoveryComplete.Store(previous)

	directory := t.TempDir()

	maintenanceGate.Lock()
	defer maintenanceGate.Unlock()

	ctx, cancel := context.WithCancel(
		context.Background(),
	)

	defer cancel()

	done := make(chan struct{})

	go func() {
		defer close(done)
		refreshModelHealth(ctx, directory)
	}()

	cancel()

	select {
	case <-done:

	case <-time.After(2 * time.Second):
		t.Fatal("Recovery ignored context cancellation")
	}

	if modelRecoveryComplete.Load() {
		t.Fatal("Cancelled recovery marked as complete")
	}
}
