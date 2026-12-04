package main

import (
	"ai-cluster/ipc"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestLiveCPUTimeCalculation(t *testing.T) {

	previous := cpuTimeSample{
		Idle:   100,
		Kernel: 300,
		User:   200,
	}

	current := cpuTimeSample{
		Idle:   140,
		Kernel: 360,
		User:   240,
	}

	load := cpuLoadBetween(previous, current)

	if load == nil || *load != 60 {
		t.Fatalf("unexpected CPU load: %v", load)
	}
}

func TestLiveCPUCounterReset(t *testing.T) {

	previous := cpuTimeSample{
		Idle:   100,
		Kernel: 300,
		User:   200,
	}

	if cpuLoadBetween(
		previous, cpuTimeSample{},
	) != nil {

		t.Fatal("counter reset produced measurement")
	}

	if cpuLoadBetween(
		previous, previous,
	) != nil {

		t.Fatal("zero interval produced measurement")
	}
}

func TestLiveCPUGenuineZero(t *testing.T) {

	load := cpuLoadBetween(
		cpuTimeSample{},
		cpuTimeSample{
			Idle:   100,
			Kernel: 100,
		},
	)

	if load == nil || *load != 0 {
		t.Fatal("valid zero was discarded")
	}
}

func TestLiveSensorFreshness(t *testing.T) {

	now := time.Now().UTC()

	if !sensorFresh(
		now.Add(-time.Second).Format(time.RFC3339Nano),
		now,
	) {
		t.Fatal("fresh sensor rejected")
	}

	for _, stamp := range []string{
		"",
		"invalid",
		now.Add(-time.Minute).Format(time.RFC3339Nano),
		now.Add(time.Minute).Format(time.RFC3339Nano),
	} {

		if sensorFresh(stamp, now) {
			t.Fatalf("invalid sensor accepted: %s", stamp)
		}
	}
}

func TestLiveGPUIdentityMatching(t *testing.T) {

	now := time.Now().UTC()

	stamp := now.Format(time.RFC3339Nano)

	records := []ipc.GPUSensors{
		{
			UUID:           "GPU-AAA",
			MeasuredAt:     stamp,
			UtilizationPct: sensorPtr(0.0),
		},
		{
			UUID:           "GPU-BBB",
			MeasuredAt:     stamp,
			UtilizationPct: sensorPtr(90.0),
		},
	}

	result := matchGPUSensors(
		"gpu-aaa", records, now,
	)

	if result == nil ||
		result.UtilizationPct == nil ||
		*result.UtilizationPct != 0 {

		t.Fatal("GPU identity or zero value lost")
	}

	if matchGPUSensors("", records, now) != nil ||
		matchGPUSensors("GPU-CCC", records, now) != nil {

		t.Fatal("unidentified GPU matched")
	}

	duplicate := append(records, records[0])

	if matchGPUSensors(
		"GPU-AAA", duplicate, now,
	) != nil {

		t.Fatal("ambiguous GPU identity accepted")
	}
}

func TestLiveTelemetryOptionalValues(t *testing.T) {

	sample := ipc.GPUSensors{
		UtilizationPct: sensorPtr(0.0),
	}

	raw, err := json.Marshal(sample)

	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(
		string(raw),
		`"utilization_pct":0`,
	) {
		t.Fatal("valid zero missing")
	}

	if strings.Contains(
		string(raw),
		`"temperature_c"`,
	) {
		t.Fatal("unsupported temperature serialized")
	}
}

func TestLiveTelemetryPreservesSchedulerBudget(t *testing.T) {

	h := &hardwareCache{}

	h.live.gpus = []ipc.GPUSensors{
		{
			UUID:          "GPU-AAA",
			MeasuredAt:    time.Now().UTC().Format(time.RFC3339Nano),
			MemoryUsedMB:  sensorPtr(uint64(700)),
			MemoryTotalMB: sensorPtr(uint64(8000)),
		},
	}

	result := &ipc.HardwareSnapshot{
		GPUs: []ipc.GPUSnapshot{
			{
				UUID:        "GPU-AAA",
				VRAMTotalMB: 8000,
				VRAMFreeMB:  5000,
			},
		},
	}

	h.attachLiveTelemetry(result)

	gpu := result.GPUs[0]

	if gpu.VRAMFreeMB != 5000 ||
		gpu.VRAMTotalMB != 8000 {

		t.Fatal("scheduler budget modified")
	}

	if gpu.Sensors == nil ||
		*gpu.Sensors.MemoryUsedMB != 700 {

		t.Fatal("physical memory sensor missing")
	}
}
