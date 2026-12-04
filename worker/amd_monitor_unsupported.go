//go:build !windows || !amd64

package main

import "context"

func runAMDMonitorLoop(
	ctx context.Context,
	cache *liveSensorCache,
) {
	// Native AMD monitor is currently Windows AMD64 only.
}
