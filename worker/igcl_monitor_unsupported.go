//go:build !windows || !amd64

package main

import "context"

func runIGCLMonitorLoop(
	ctx context.Context,
	cache *liveSensorCache,
) {
}
