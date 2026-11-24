package main

import (
	"ai-cluster/protocol"
	"testing"
	"time"
)

func TestInstalledRuntimeHealthIndependence(t *testing.T) {

	pruneInstalledRuntimeHealth(nil)
	defer pruneInstalledRuntimeHealth(nil)

	now := time.Now().UTC()

	setInstalledRuntimeHealth(
		protocol.InstalledRuntimeTelemetry{
			ID:         "cuda12",
			Backend:    "CUDA",
			Ready:      true,
			MeasuredAt: now,
		},
	)

	setInstalledRuntimeHealth(
		protocol.InstalledRuntimeTelemetry{
			ID:         "vulkan",
			Backend:    "Vulkan",
			Ready:      false,
			MeasuredAt: now,
		},
	)

	states := snapshotInstalledRuntimeHealth()

	if len(states) != 2 {
		t.Fatal("Expected two independent runtime states")
	}

	if states[0].ID != "cuda12" ||
		!states[0].Ready ||
		states[1].ID != "vulkan" ||
		states[1].Ready {

		t.Fatalf("Incorrect runtime health: %+v", states)
	}
}

func TestInstalledRuntimeHealthExpiry(t *testing.T) {

	pruneInstalledRuntimeHealth(nil)
	defer pruneInstalledRuntimeHealth(nil)

	setInstalledRuntimeHealth(
		protocol.InstalledRuntimeTelemetry{
			ID:         "expired",
			Backend:    "CUDA",
			Ready:      true,
			MeasuredAt: time.Now().Add(-time.Hour),
		},
	)

	if len(snapshotInstalledRuntimeHealth()) != 0 {
		t.Fatal("Expired runtime health retained")
	}
}

func TestInstalledRuntimeHealthPruning(t *testing.T) {

	pruneInstalledRuntimeHealth(nil)
	defer pruneInstalledRuntimeHealth(nil)

	for _, id := range []string{"cuda12", "vulkan"} {

		setInstalledRuntimeHealth(
			protocol.InstalledRuntimeTelemetry{
				ID:         id,
				Ready:      true,
				MeasuredAt: time.Now().UTC(),
			},
		)
	}

	pruneInstalledRuntimeHealth([]string{"cuda12"})

	states := snapshotInstalledRuntimeHealth()

	if len(states) != 1 ||
		states[0].ID != "cuda12" {

		t.Fatal("Unauthorized runtime health retained")
	}
}

func TestInstalledRuntimeHealthSnapshotIsolation(t *testing.T) {

	pruneInstalledRuntimeHealth(nil)
	defer pruneInstalledRuntimeHealth(nil)

	setInstalledRuntimeHealth(
		protocol.InstalledRuntimeTelemetry{
			ID:         "cuda12",
			Ready:      true,
			MeasuredAt: time.Now().UTC(),
		},
	)

	first := snapshotInstalledRuntimeHealth()

	first[0].Ready = false

	second := snapshotInstalledRuntimeHealth()

	if !second[0].Ready {
		t.Fatal("Snapshot modified internal health state")
	}
}
