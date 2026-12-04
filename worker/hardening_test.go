package main

import (
	"ai-cluster/ipc"
	"strings"
	"testing"
	"time"
)

func TestHardeningRepeatedGPUActivitySample(
	t *testing.T,
) {

	now := time.Now()

	activity := &ipc.GPUActivitySnapshot{
		MeasuredAt: now.UTC().Format(time.RFC3339Nano),

		AttributionAvailable: true,

		ExternalBusyPct: sensorPtr(80.0),
	}

	var debounce gpuActivityDebounce

	for i := 0; i < 10; i++ {

		if debounce.observe(
			activity,
			35,
			now.Add(time.Duration(i)*time.Millisecond),
		) == policyActive {

			t.Fatal("one cached sample counted multiple times")
		}
	}
}

func TestHardeningGPUActivitySampleGap(
	t *testing.T,
) {

	now := time.Now()

	var debounce gpuActivityDebounce

	activity := &ipc.GPUActivitySnapshot{
		AttributionAvailable: true,
		ExternalBusyPct:      sensorPtr(80.0),
	}

	for _, offset := range []time.Duration{
		0,
		time.Second,
		8 * time.Second,
	} {

		stamp := now.Add(offset)

		activity.MeasuredAt =
			stamp.UTC().Format(time.RFC3339Nano)

		if debounce.observe(
			activity, 35, stamp,
		) == policyActive {

			t.Fatal("discontinuous samples triggered protection")
		}
	}
}

func TestHardeningMissingHotGPURecovery(
	t *testing.T,
) {

	config := defaultAdaptivePolicy()

	tracker := thermalRecoveryTracker{}

	hot := ipc.GPUSensors{
		Source:       "NVML",
		UUID:         "GPU-AAA",
		TemperatureC: sensorPtr(90.0),
	}

	cool := ipc.GPUSensors{
		Source:       "NVML",
		UUID:         "GPU-BBB",
		TemperatureC: sensorPtr(60.0),
	}

	if tracker.observe(
		[]ipc.GPUSensors{hot, cool},
		config,
		false,
	) {

		t.Fatal("hot GPU permitted recovery")
	}

	if tracker.observe(
		[]ipc.GPUSensors{cool},
		config,
		true,
	) {

		t.Fatal("missing overheated GPU permitted recovery")
	}

	hot.TemperatureC = sensorPtr(70.0)

	if !tracker.observe(
		[]ipc.GPUSensors{hot, cool},
		config,
		true,
	) {

		t.Fatal("verified thermal recovery rejected")
	}
}

func TestHardeningMissingHotspotRecovery(
	t *testing.T,
) {

	config := defaultAdaptivePolicy()

	tracker := thermalRecoveryTracker{}

	sample := ipc.GPUSensors{
		Source:       "ADLX",
		PCIBusID:     "03:00.0",
		TemperatureC: sensorPtr(70.0),
		HotspotC:     sensorPtr(110.0),
	}

	if tracker.observe(
		[]ipc.GPUSensors{sample},
		config,
		false,
	) {

		t.Fatal("overheated hotspot permitted recovery")
	}

	sample.HotspotC = nil

	if tracker.observe(
		[]ipc.GPUSensors{sample},
		config,
		true,
	) {

		t.Fatal("missing hotspot permitted recovery")
	}

	sample.HotspotC = sensorPtr(90.0)

	if !tracker.observe(
		[]ipc.GPUSensors{sample},
		config,
		true,
	) {

		t.Fatal("valid hotspot recovery rejected")
	}
}

func TestHardeningOperationsIPCSize(
	t *testing.T,
) {

	tracker := newTestOperationTracker()

	// JSON escaping can make a valid display name
	// significantly larger than its rune count.
	name := strings.Repeat("<", 160)

	for i := 0; i < 100; i++ {

		id := tracker.begin(
			"runtime",
			name,
			100,
			"",
		)

		tracker.finish(id, nil)
	}

	response, err := ipc.NewResponse(
		"hardening-test",
		tracker.snapshot(),
	)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := ipc.Frame(response); err != nil {
		t.Fatalf("operation response exceeds IPC limit: %v", err)
	}
}
