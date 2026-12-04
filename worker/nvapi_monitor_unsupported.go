//go:build !windows || !amd64

package main

import "context"

func runNVAPIMonitorLoop(
	ctx context.Context,
	cache *liveSensorCache,
) {
}
