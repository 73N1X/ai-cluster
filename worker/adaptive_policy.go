package main

import (
	"ai-cluster/ipc"
	"context"
	"time"
)

type adaptivePolicyConfig struct {
	GamingProtection      bool
	BatteryProtection     bool
	ThermalProtection     bool
	ExternalGPUProtection bool

	ExternalGPUThreshold float64

	ThermalHigh float64
	ThermalLow  float64

	HotspotHigh float64
	HotspotLow  float64

	RecoveryDelay time.Duration
}

func defaultAdaptivePolicy() adaptivePolicyConfig {
	return adaptivePolicyConfig{
		GamingProtection:      true,
		BatteryProtection:     true,
		ThermalProtection:     true,
		ExternalGPUProtection: true,

		ExternalGPUThreshold: 35,

		ThermalHigh: 85,
		ThermalLow:  75,

		HotspotHigh: 105,
		HotspotLow:  95,

		RecoveryDelay: 60 * time.Second,
	}
}

type policySignal uint8

const (
	policyUnknown policySignal = iota
	policyClear
	policyActive
)

type adaptiveObservation struct {
	thermalSensors         []ipc.GPUSensors
	AttributedGPU          policySignal
	AttributedGPUAvailable bool
	Fullscreen             policySignal
	Battery                policySignal

	Thermal          policySignal
	ThermalRecovered policySignal

	ExternalGPU policySignal

	WorkerActive bool
}

type adaptiveLatch struct {
	active     bool
	clearSince time.Time
}

func (l *adaptiveLatch) update(
	signal policySignal,
	now time.Time,
	delay time.Duration,
) bool {

	switch signal {

	case policyActive:

		l.active = true
		l.clearSince = time.Time{}

	case policyClear:

		if !l.active {
			return false
		}

		if l.clearSince.IsZero() {
			l.clearSince = now
		}

		if now.Sub(l.clearSince) >= delay {

			l.active = false
			l.clearSince = time.Time{}
		}

	default:

		// Missing telemetry must not cause an
		// existing protection to disappear.
		l.clearSince = time.Time{}
	}

	return l.active
}

type adaptivePolicyEngine struct {
	thermalRecovery  thermalRecoveryTracker
	activityDebounce gpuActivityDebounce
	config           adaptivePolicyConfig

	gaming      adaptiveLatch
	battery     adaptiveLatch
	thermal     adaptiveLatch
	externalGPU adaptiveLatch
}

func (p *adaptivePolicyEngine) apply(
	controller *availabilityController,
	reason availabilityReason,
	latch *adaptiveLatch,
	enabled bool,
	signal policySignal,
	cancelActive bool,
	now time.Time,
) {

	if !enabled {

		*latch = adaptiveLatch{}

		controller.SetBlock(reason, false)

		return
	}

	previous := latch.active

	active := latch.update(
		signal,
		now,
		p.config.RecoveryDelay,
	)

	if active && !previous && cancelActive {

		controller.BlockAndCancel(reason)

	} else {

		controller.SetBlock(reason, active)
	}
}

func (p *adaptivePolicyEngine) observe(
	controller *availabilityController,
	observation adaptiveObservation,
	now time.Time,
) {

	thermalSignal := observation.Thermal

	recoveredSensors := p.thermalRecovery.observe(
		observation.thermalSensors,
		p.config,
		p.thermal.active,
	)

	if p.thermal.active &&
		thermalSignal != policyActive {

		// Recovery uses a lower threshold.
		thermalSignal = observation.ThermalRecovered

		if !recoveredSensors {
			thermalSignal = policyUnknown
		}
	}

	p.apply(
		controller,
		availabilityThermal,
		&p.thermal,
		p.config.ThermalProtection,
		thermalSignal,
		true,
		now,
	)

	p.apply(
		controller,
		availabilityBattery,
		&p.battery,
		p.config.BatteryProtection,
		observation.Battery,
		true,
		now,
	)

	p.apply(
		controller,
		availabilityGaming,
		&p.gaming,
		p.config.GamingProtection,
		observation.Fullscreen,
		true,
		now,
	)

	external := observation.ExternalGPU

	if observation.AttributedGPUAvailable {

		external = observation.AttributedGPU

	} else if observation.WorkerActive {

		// Total GPU utilization cannot establish
		// which process is using the GPU.
		external = policyUnknown
	}

	p.apply(
		controller,
		availabilityExternalGPU,
		&p.externalGPU,
		p.config.ExternalGPUProtection,
		external,
		observation.AttributedGPUAvailable &&
			external == policyActive,
		now,
	)
}

func batteryPolicySignal(
	system *ipc.SystemSensors,
) policySignal {

	if system == nil {
		return policyUnknown
	}

	if system.BatteryPresent != nil &&
		!*system.BatteryPresent {

		return policyClear
	}

	if system.OnACPower != nil &&
		*system.OnACPower {

		return policyClear
	}

	if system.BatteryPresent == nil ||
		system.OnACPower == nil {

		return policyUnknown
	}

	if *system.BatteryPresent &&
		!*system.OnACPower {

		return policyActive
	}

	return policyUnknown
}

func gpuPolicySignals(
	sensors []ipc.GPUSensors,
	config adaptivePolicyConfig,
) (
	thermal policySignal,
	recovered policySignal,
	external policySignal,
) {

	thermal = policyUnknown
	recovered = policyUnknown
	external = policyUnknown

	temperatures := 0
	allCool := true

	utilization := 0
	externalBusy := false

	for _, sensor := range sensors {

		if sensor.TemperatureC != nil {

			temperatures++

			if *sensor.TemperatureC >= config.ThermalHigh {
				thermal = policyActive
			}

			if *sensor.TemperatureC > config.ThermalLow {
				allCool = false
			}
		}

		if sensor.HotspotC != nil {

			temperatures++

			if *sensor.HotspotC >= config.HotspotHigh {
				thermal = policyActive
			}

			if *sensor.HotspotC > config.HotspotLow {
				allCool = false
			}
		}

		if sensor.UtilizationPct != nil {

			utilization++

			if *sensor.UtilizationPct >=
				config.ExternalGPUThreshold {

				externalBusy = true
			}
		}
	}

	if temperatures > 0 {

		if thermal != policyActive {
			thermal = policyClear
		}

		if allCool {
			recovered = policyClear
		}
	}

	if externalBusy {
		external = policyActive
	} else if utilization > 0 {
		external = policyClear
	}

	return thermal, recovered, external
}

func collectAdaptiveObservation(
	hardware *hardwareCache,
	controller *availabilityController,
	config adaptivePolicyConfig,
) adaptiveObservation {

	now := time.Now().UTC()

	observation := adaptiveObservation{
		Fullscreen: sampleForegroundActivity(),

		WorkerActive: controller.Snapshot().Active > 0,
	}

	hardware.live.mu.RLock()

	var system *ipc.SystemSensors

	if hardware.live.system != nil &&
		sensorFresh(
			hardware.live.system.MeasuredAt,
			now,
		) {

		system = hardware.live.system
	}

	var sensors []ipc.GPUSensors

	for _, sensor := range hardware.live.gpus {

		if sensorFresh(sensor.MeasuredAt, now) {
			sensors = append(sensors, sensor)
		}
	}

	hardware.live.mu.RUnlock()

	observation.thermalSensors = sensors

	observation.Battery = batteryPolicySignal(system)

	observation.Thermal,
		observation.ThermalRecovered,
		observation.ExternalGPU =
		gpuPolicySignals(sensors, config)

	return observation
}

func runAdaptiveResourcePolicy(
	ctx context.Context,
	hardware *hardwareCache,
	controller *availabilityController,
) {

	config := defaultAdaptivePolicy()

	if loaded, err := loadAdaptivePolicyPreferences(); err == nil {
		config = loaded
	}

	var lastPolicyRead time.Time

	policy := adaptivePolicyEngine{
		config: config,
	}

	runHardwareLoop(
		ctx,
		time.Second,
		func() {

			now := time.Now()

			if lastPolicyRead.IsZero() ||
				now.Sub(lastPolicyRead) >= 5*time.Second {

				lastPolicyRead = now

				if loaded, err := loadAdaptivePolicyPreferences(); err == nil {

					if loaded != policy.config {
						policy.activityDebounce = gpuActivityDebounce{}
					}

					policy.config = loaded
					config = loaded
				}
			}

			observation := collectAdaptiveObservation(
				hardware,
				controller,
				config,
			)

			if ctx.Err() != nil {
				return
			}

			hardware.live.mu.RLock()

			activity := hardware.live.activity

			hardware.live.mu.RUnlock()

			if activity != nil &&
				activity.AttributionAvailable &&
				activity.ExternalBusyPct != nil &&
				sensorFresh(
					activity.MeasuredAt,
					time.Now(),
				) {

				observation.AttributedGPUAvailable = true

				observation.AttributedGPU =
					policy.activityDebounce.observe(
						activity,
						config.ExternalGPUThreshold,
						time.Now(),
					)

			} else {

				policy.activityDebounce = gpuActivityDebounce{}
			}

			policy.observe(
				controller,
				observation,
				time.Now(),
			)
		},
	)
}
