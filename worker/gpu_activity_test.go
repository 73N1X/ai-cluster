package main

import (
	"ai-cluster/ipc"
	"context"
	"testing"
	"time"
)

func TestGPUActivityProcessOwnership(t *testing.T) {

	parents := map[uint32]uint32{
		100: 1,
		101: 100,
		102: 101,
		200: 1,
		201: 200,
	}

	owned := workerProcessTree(100, parents)

	if !owned[100] ||
		!owned[101] ||
		!owned[102] ||
		owned[200] ||
		owned[201] {

		t.Fatal("incorrect Worker process attribution")
	}
}

func TestGPUActivityEngineAggregation(t *testing.T) {

	now := time.Now()

	parents := map[uint32]uint32{
		100: 1,
		101: 100,
		200: 1,
		201: 1,
	}

	suffix := "_luid_0x00000000_0x00000001_phys_0_eng_0_engtype_3D"

	readings := []gpuEngineReading{
		{
			Instance:    "pid_101" + suffix,
			Utilization: 40,
		},
		{
			Instance:    "pid_200" + suffix,
			Utilization: 25,
		},
		{
			Instance:    "pid_201" + suffix,
			Utilization: 20,
		},
		{
			Instance:    "pid_999" + suffix,
			Utilization: 90,
		},
	}

	activity := summarizeGPUActivity(
		readings,
		workerProcessTree(100, parents),
		parents,
		now,
	)

	if activity == nil ||
		*activity.WorkerBusyPct != 40 ||
		*activity.ExternalBusyPct != 45 ||
		activity.ExternalProcesses != 2 {

		t.Fatal("invalid GPU engine aggregation")
	}
}

func TestGPUActivityDebounce(t *testing.T) {

	now := time.Now()

	activity := &ipc.GPUActivitySnapshot{
		AttributionAvailable: true,
		ExternalBusyPct:      sensorPtr(80.0),
	}

	var debounce gpuActivityDebounce

	for i := 0; i < 3; i++ {

		stamp := now.Add(
			time.Duration(i) * time.Second,
		)

		activity.MeasuredAt = stamp.UTC().Format(
			time.RFC3339Nano,
		)

		signal := debounce.observe(
			activity, 35, stamp,
		)

		if i < 2 && signal == policyActive {
			t.Fatal("protection triggered prematurely")
		}

		if i == 2 && signal != policyActive {
			t.Fatal("sustained GPU activity not detected")
		}
	}
}

func TestGPUActivityExternalCancelsActiveWorker(
	t *testing.T,
) {

	controller := newAvailabilityController()

	ctx, release, ok :=
		controller.BeginContext(context.Background())

	if !ok {
		t.Fatal("initial admission failed")
	}

	defer release()

	policy := adaptivePolicyEngine{
		config: defaultAdaptivePolicy(),
	}

	policy.observe(
		controller,
		adaptiveObservation{
			WorkerActive:           true,
			AttributedGPUAvailable: true,
			AttributedGPU:          policyActive,
		},
		time.Now(),
	)

	if controller.Accepting() || ctx.Err() == nil {
		t.Fatal("external GPU activity did not cancel execution")
	}
}

func TestResourcePolicyValidation(t *testing.T) {

	policy := ipc.DefaultResourcePolicy()

	if err := policy.Validate(); err != nil {
		t.Fatal(err)
	}

	policy.ThermalLow = policy.ThermalHigh

	if policy.Validate() == nil {
		t.Fatal("invalid thermal hysteresis accepted")
	}

	policy = ipc.DefaultResourcePolicy()
	policy.RecoverySeconds = -1

	if policy.Validate() == nil {
		t.Fatal("negative recovery accepted")
	}
}
