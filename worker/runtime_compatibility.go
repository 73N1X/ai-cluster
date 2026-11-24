package main

import (
	"ai-cluster/protocol"
	"fmt"
	"runtime"
	"time"
)

func checkRuntimeCompatibility(
	distribution *protocol.RuntimeDistribution,
	compute *protocol.ComputeTelemetry,
) error {
	return checkRuntimeCompatibilityForPlatform(
		distribution,
		compute,
		runtime.GOOS,
		runtime.GOARCH,
	)
}

func checkRuntimeCompatibilityForPlatform(
	distribution *protocol.RuntimeDistribution,
	compute *protocol.ComputeTelemetry,
	operatingSystem string,
	architecture string,
) error {
	if distribution.OS != operatingSystem ||
		distribution.Arch != architecture {
		return fmt.Errorf("runtime platform mismatch")
	}

	if compute == nil {
		return fmt.Errorf("compute telemetry unavailable")
	}

	if compute.MeasuredAt.IsZero() ||
		time.Since(compute.MeasuredAt) > 10*time.Minute ||
		compute.MeasuredAt.After(
			time.Now().Add(5*time.Minute),
		) {
		return fmt.Errorf("compute telemetry expired")
	}

	if !compute.CUDAInitialized {
		return fmt.Errorf("CUDA not initialized")
	}

	if compute.CUDADriverAPI <
		distribution.MinCUDADriverAPI {
		return fmt.Errorf(
			"CUDA driver API insufficient: %d < %d",
			compute.CUDADriverAPI,
			distribution.MinCUDADriverAPI,
		)
	}

	compatible := false

	for _, device := range compute.CUDADevices {
		if device.ComputeMajor >=
			distribution.MinComputeMajor {
			compatible = true
			break
		}
	}

	if !compatible {
		return fmt.Errorf("no compatible CUDA devices")
	}

	if compute.DiskTotalBytes == 0 ||
		compute.DiskFreeBytes > compute.DiskTotalBytes ||
		distribution.RequiredDiskBytes <= 0 ||
		compute.DiskFreeBytes <
			uint64(distribution.RequiredDiskBytes) {
		return fmt.Errorf("insufficient runtime storage")
	}

	return nil
}
