//go:build !windows

package main

import "context"

func runSystemSensorLoop(
	ctx context.Context,
	cache *liveSensorCache,
) {
	// Unsupported platform: no synthetic measurements.
}

func runGPUSensorLoop(
	ctx context.Context,
	cache *liveSensorCache,
) {
	// Unsupported platform: no synthetic measurements.
}
