//go:build !windows

package main

func loadAdaptivePolicyPreferences() (
	adaptivePolicyConfig,
	error,
) {
	return defaultAdaptivePolicy(), nil
}
