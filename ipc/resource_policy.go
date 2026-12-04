package ipc

import (
	"fmt"
	"math"
)

type ResourcePolicy struct {
	GamingProtection      bool `json:"gaming_protection"`
	BatteryProtection     bool `json:"battery_protection"`
	ThermalProtection     bool `json:"thermal_protection"`
	ExternalGPUProtection bool `json:"external_gpu_protection"`

	ExternalGPUThreshold float64 `json:"external_gpu_threshold"`

	ThermalHigh float64 `json:"thermal_high"`
	ThermalLow  float64 `json:"thermal_low"`

	HotspotHigh float64 `json:"hotspot_high"`
	HotspotLow  float64 `json:"hotspot_low"`

	RecoverySeconds int `json:"recovery_seconds"`
}

func DefaultResourcePolicy() ResourcePolicy {

	return ResourcePolicy{
		GamingProtection:      true,
		BatteryProtection:     true,
		ThermalProtection:     true,
		ExternalGPUProtection: true,

		ExternalGPUThreshold: 35,

		ThermalHigh: 85,
		ThermalLow:  75,

		HotspotHigh: 105,
		HotspotLow:  95,

		RecoverySeconds: 60,
	}
}

func (p ResourcePolicy) Validate() error {

	inRange := func(v, low, high float64) bool {

		return !math.IsNaN(v) &&
			!math.IsInf(v, 0) &&
			v >= low &&
			v <= high
	}

	if !inRange(p.ExternalGPUThreshold, 10, 95) {
		return fmt.Errorf(
			"external GPU threshold must be between 10 and 95 percent",
		)
	}

	if !inRange(p.ThermalHigh, 60, 95) ||
		!inRange(p.ThermalLow, 40, 90) ||
		p.ThermalHigh-p.ThermalLow < 5 {

		return fmt.Errorf("invalid GPU thermal thresholds")
	}

	if !inRange(p.HotspotHigh, 70, 110) ||
		!inRange(p.HotspotLow, 50, 105) ||
		p.HotspotHigh-p.HotspotLow < 5 {

		return fmt.Errorf("invalid GPU hotspot thresholds")
	}

	if p.RecoverySeconds < 10 ||
		p.RecoverySeconds > 600 {

		return fmt.Errorf(
			"recovery interval must be between 10 and 600 seconds",
		)
	}

	return nil
}

type GPUActivitySnapshot struct {
	Source     string `json:"source"`
	MeasuredAt string `json:"measured_at"`

	ExternalBusyPct *float64 `json:"external_busy_pct,omitempty"`
	WorkerBusyPct   *float64 `json:"worker_busy_pct,omitempty"`

	ExternalProcesses int `json:"external_processes"`

	AttributionAvailable bool `json:"attribution_available"`
}
