//go:build !windows || !amd64

package main

import "context"

func runSystemHardwareLoop(
	ctx context.Context,
	cache *liveSensorCache,
) {
}
