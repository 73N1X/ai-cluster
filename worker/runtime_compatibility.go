package main

import (
	"ai-cluster/protocol"
	"fmt"
	"runtime"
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
	if !protocol.RuntimeHardwareCompatible(
		distribution,
		compute,
		operatingSystem,
		architecture,
	) {
		return fmt.Errorf(
			"runtime incompatible with hardware or driver",
		)
	}

	if !protocol.RuntimeStorageCompatible(
		distribution,
		compute,
	) {
		return fmt.Errorf(
			"insufficient runtime storage",
		)
	}

	return nil
}

func runtimeHardwareCompatibleForWorker(
	distribution *protocol.RuntimeDistribution,
	compute *protocol.ComputeTelemetry,
) bool {
	return protocol.RuntimeHardwareCompatible(
		distribution,
		compute,
		runtime.GOOS,
		runtime.GOARCH,
	)
}
