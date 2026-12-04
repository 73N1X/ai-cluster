package main

import (
	"ai-cluster/ipc"
	"context"
	"testing"
	"time"
)

func TestAdaptiveProtectionCancelsGamingExecution(
	t *testing.T,
) {

	c := newAvailabilityController()

	ctx, release, accepted :=
		c.BeginContext(context.Background())

	if !accepted {
		t.Fatal("initial execution rejected")
	}

	defer release()

	policy := adaptivePolicyEngine{
		config: defaultAdaptivePolicy(),
	}

	policy.observe(
		c,
		adaptiveObservation{
			Fullscreen: policyActive,
		},
		time.Now(),
	)

	if c.Accepting() {
		t.Fatal("fullscreen protection not enforced")
	}

	if ctx.Err() == nil {
		t.Fatal("active execution was not cancelled")
	}
}

func TestAdaptiveRecoveryCooldown(t *testing.T) {

	c := newAvailabilityController()

	policy := adaptivePolicyEngine{
		config: defaultAdaptivePolicy(),
	}

	now := time.Now()

	policy.observe(
		c,
		adaptiveObservation{
			Fullscreen: policyActive,
		},
		now,
	)

	policy.observe(
		c,
		adaptiveObservation{
			Fullscreen: policyClear,
		},
		now.Add(time.Second),
	)

	policy.observe(
		c,
		adaptiveObservation{
			Fullscreen: policyClear,
		},
		now.Add(30*time.Second),
	)

	if c.Accepting() {
		t.Fatal("Worker resumed before cooldown")
	}

	policy.observe(
		c,
		adaptiveObservation{
			Fullscreen: policyClear,
		},
		now.Add(61*time.Second),
	)

	if !c.Accepting() {
		t.Fatal("Worker did not recover")
	}
}

func TestAdaptiveUnknownDoesNotClearProtection(
	t *testing.T,
) {

	c := newAvailabilityController()

	policy := adaptivePolicyEngine{
		config: defaultAdaptivePolicy(),
	}

	now := time.Now()

	policy.observe(
		c,
		adaptiveObservation{
			Battery: policyActive,
		},
		now,
	)

	policy.observe(
		c,
		adaptiveObservation{},
		now.Add(time.Minute),
	)

	if c.Accepting() {
		t.Fatal("missing sensor cleared battery protection")
	}
}

func TestAdaptiveDoesNotClearManualPause(
	t *testing.T,
) {

	c := newAvailabilityController()

	c.SetBlock(availabilityManualPause, true)

	policy := adaptivePolicyEngine{
		config: defaultAdaptivePolicy(),
	}

	now := time.Now()

	policy.observe(
		c,
		adaptiveObservation{
			Fullscreen: policyActive,
		},
		now,
	)

	policy.observe(
		c,
		adaptiveObservation{
			Fullscreen: policyClear,
		},
		now.Add(time.Second),
	)

	policy.observe(
		c,
		adaptiveObservation{
			Fullscreen: policyClear,
		},
		now.Add(2*time.Minute),
	)

	if c.Accepting() {
		t.Fatal("automatic recovery cleared manual pause")
	}
}

func TestAdaptiveIgnoresOwnGPULoad(t *testing.T) {

	c := newAvailabilityController()

	policy := adaptivePolicyEngine{
		config: defaultAdaptivePolicy(),
	}

	policy.observe(
		c,
		adaptiveObservation{
			ExternalGPU:  policyActive,
			WorkerActive: true,
		},
		time.Now(),
	)

	if !c.Accepting() {
		t.Fatal("own computation treated as external GPU load")
	}
}

func TestAdaptiveExternalGPUBlocksAdmission(
	t *testing.T,
) {

	c := newAvailabilityController()

	policy := adaptivePolicyEngine{
		config: defaultAdaptivePolicy(),
	}

	policy.observe(
		c,
		adaptiveObservation{
			ExternalGPU: policyActive,
		},
		time.Now(),
	)

	if c.Accepting() {
		t.Fatal("external GPU protection not enforced")
	}
}

func TestAdaptiveThermalHysteresis(t *testing.T) {

	config := defaultAdaptivePolicy()

	hot := []ipc.GPUSensors{
		{
			TemperatureC: sensorPtr(90.0),
			HotspotC:     sensorPtr(108.0),
		},
	}

	thermal, recovered, _ :=
		gpuPolicySignals(hot, config)

	if thermal != policyActive ||
		recovered == policyClear {

		t.Fatal("overtemperature not detected")
	}

	warm := []ipc.GPUSensors{
		{
			TemperatureC: sensorPtr(80.0),
			HotspotC:     sensorPtr(100.0),
		},
	}

	thermal, recovered, _ =
		gpuPolicySignals(warm, config)

	if thermal == policyActive ||
		recovered == policyClear {

		t.Fatal("incorrect thermal hysteresis")
	}

	cool := []ipc.GPUSensors{
		{
			TemperatureC: sensorPtr(70.0),
			HotspotC:     sensorPtr(85.0),
		},
	}

	thermal, recovered, _ =
		gpuPolicySignals(cool, config)

	if thermal != policyClear ||
		recovered != policyClear {

		t.Fatal("thermal recovery unavailable")
	}
}

func TestAdaptiveBatterySignals(t *testing.T) {

	if batteryPolicySignal(nil) != policyUnknown {
		t.Fatal("unknown battery status fabricated")
	}

	desktop := &ipc.SystemSensors{
		BatteryPresent: sensorPtr(false),
	}

	if batteryPolicySignal(desktop) != policyClear {
		t.Fatal("desktop incorrectly protected")
	}

	laptop := &ipc.SystemSensors{
		BatteryPresent: sensorPtr(true),
		OnACPower:      sensorPtr(false),
	}

	if batteryPolicySignal(laptop) != policyActive {
		t.Fatal("battery-powered laptop not protected")
	}

	laptop.OnACPower = sensorPtr(true)

	if batteryPolicySignal(laptop) != policyClear {
		t.Fatal("AC recovery not detected")
	}
}

func TestAdaptiveMissingGPUSensors(t *testing.T) {

	thermal, recovered, external :=
		gpuPolicySignals(
			nil,
			defaultAdaptivePolicy(),
		)

	if thermal != policyUnknown ||
		recovered != policyUnknown ||
		external != policyUnknown {

		t.Fatal("missing GPU measurements fabricated")
	}
}
