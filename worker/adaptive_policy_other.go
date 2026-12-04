//go:build !windows

package main

import "context"

func sampleForegroundActivity() policySignal {
	return policyUnknown
}

func startAdaptiveResourcePolicy(
	ctx context.Context,
	cache *hardwareCache,
) {
	// No unsupported or fabricated measurements.
}
