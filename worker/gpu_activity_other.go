//go:build !windows || !amd64

package main

import "context"

func runGPUActivitySampler(
	ctx context.Context,
	hardware *hardwareCache,
) {
}
