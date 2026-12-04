package main

import (
	"ai-cluster/protocol"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var cudaDeviceUUID = regexp.MustCompile(
	`(?i)^GPU-[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`,
)

func validateComputeTelemetry(
	node *protocol.Node,
) error {
	// Inference is not available in this release.
	if node.Capabilities != nil {
		node.Capabilities.ComputeReady = false
	}

	if node.Compute == nil {
		return nil
	}

	compute := node.Compute

	normalizeVulkanTelemetry(node)

	if compute.MeasuredAt.IsZero() ||
		compute.MeasuredAt.After(
			time.Now().UTC().Add(5*time.Minute),
		) {
		return fmt.Errorf("invalid compute timestamp")
	}

	if compute.DiskFreeBytes > compute.DiskTotalBytes {
		return fmt.Errorf("invalid disk capacity")
	}

	if len(compute.Error) > 2048 {
		return fmt.Errorf("compute error too long")
	}

	if compute.CUDADriverAPI < 0 ||
		compute.CUDADriverAPI > 100000 {
		return fmt.Errorf("invalid CUDA driver API")
	}

	if len(compute.CUDADevices) > 32 {
		return fmt.Errorf("too many CUDA devices")
	}

	if !compute.CUDAInitialized {
		compute.CUDADevices = nil
		normalizePhysicalGPUIdentity(node)
		normalizeInstalledRuntimeTelemetry(node)
		normalizeRuntimeTelemetry(node)
		normalizeModelTelemetry(node)
		normalizeInferenceEngineTelemetry(node)
		return nil
	}

	if compute.CUDADriverAPI == 0 ||
		len(compute.CUDADevices) == 0 {
		return fmt.Errorf("inconsistent CUDA initialization")
	}

	indexes := make(map[int]bool)
	uuids := make(map[string]bool)

	for i := range compute.CUDADevices {

		normalizeCUDADeviceIdentity(
			&compute.CUDADevices[i],
		)

		device := compute.CUDADevices[i]

		if device.Index < 0 ||
			device.Index >= 32 ||
			indexes[device.Index] {
			return fmt.Errorf("invalid CUDA device index")
		}

		indexes[device.Index] = true

		uuid := strings.ToLower(device.UUID)

		if !cudaDeviceUUID.MatchString(device.UUID) ||
			uuids[uuid] {
			return fmt.Errorf("invalid CUDA device UUID")
		}

		uuids[uuid] = true

		if len(device.Name) == 0 ||
			len(device.Name) > 256 {
			return fmt.Errorf("invalid CUDA device name")
		}

		if device.ComputeMajor < 1 ||
			device.ComputeMajor > 99 ||
			device.ComputeMinor < 0 ||
			device.ComputeMinor > 99 {
			return fmt.Errorf("invalid compute capability")
		}

		if device.MemoryBytes == 0 ||
			device.MemoryBytes > 16*1024*1024*1024*1024 {
			return fmt.Errorf("invalid CUDA memory capacity")
		}
	}

	normalizePhysicalGPUIdentity(node)
	normalizeInstalledRuntimeTelemetry(node)
	normalizeRuntimeTelemetry(node)
	normalizeModelTelemetry(node)
	normalizeInferenceEngineTelemetry(node)

	return nil
}
