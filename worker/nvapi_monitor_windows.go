//go:build windows && amd64

package main

import (
	"context"
	"os"
)

func runNVAPIMonitorLoop(
	ctx context.Context,
	cache *liveSensorCache,
) {

	if os.Getenv(
		"INFERION_EXPERIMENTAL_NVAPI_MONITOR",
	) != "1" {

		return
	}

	superviseGPUProvider(ctx, cache, "nvapi")
}
