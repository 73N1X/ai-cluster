//go:build windows

package main

import (
	"ai-cluster/lifecycle"
	"time"
)

func loadAdaptivePolicyPreferences() (
	adaptivePolicyConfig,
	error,
) {

	policy, err :=
		lifecycle.LoadResourcePolicy()

	if err != nil {
		return defaultAdaptivePolicy(), err
	}

	return adaptivePolicyConfig{
		GamingProtection:      policy.GamingProtection,
		BatteryProtection:     policy.BatteryProtection,
		ThermalProtection:     policy.ThermalProtection,
		ExternalGPUProtection: policy.ExternalGPUProtection,

		ExternalGPUThreshold: policy.ExternalGPUThreshold,

		ThermalHigh: policy.ThermalHigh,
		ThermalLow:  policy.ThermalLow,

		HotspotHigh: policy.HotspotHigh,
		HotspotLow:  policy.HotspotLow,

		RecoveryDelay: time.Duration(policy.RecoverySeconds) * time.Second,
	}, nil
}
