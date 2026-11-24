package protocol

import (
	"fmt"
	"time"
)

func RuntimeHardwareCompatible(
	distribution *RuntimeDistribution,
	compute *ComputeTelemetry,
	operatingSystem string,
	architecture string,
) bool {

	if distribution == nil ||
		compute == nil ||
		distribution.OS != operatingSystem ||
		distribution.Arch != architecture {

		return false
	}

	now := time.Now()

	switch distribution.Backend {

	case "CUDA":

		if !compute.CUDAInitialized ||
			compute.MeasuredAt.IsZero() ||
			now.Sub(compute.MeasuredAt) > 10*time.Minute ||
			compute.MeasuredAt.After(now.Add(5*time.Minute)) ||
			compute.CUDADriverAPI < distribution.MinCUDADriverAPI {

			return false
		}

		for _, device := range compute.CUDADevices {

			if device.ComputeMajor < distribution.MinComputeMajor {
				continue
			}

			if device.ComputeMajor >= 12 &&
				distribution.CUDAToolkit < 12080 {

				continue
			}

			return true
		}

	case "Vulkan":

		vulkan := compute.Vulkan

		if vulkan == nil ||
			!vulkan.Initialized ||
			vulkan.MeasuredAt.IsZero() ||
			now.Sub(vulkan.MeasuredAt) > 10*time.Minute ||
			vulkan.MeasuredAt.After(now.Add(5*time.Minute)) ||
			distribution.MinVulkanAPIVersion < VulkanAPIVersion12 ||
			vulkan.InstanceAPIVersion>>29 != 0 ||
			vulkan.InstanceAPIVersion < distribution.MinVulkanAPIVersion {

			return false
		}

		for _, device := range vulkan.Devices {

			if device.APIVersion>>29 != 0 ||
				device.APIVersion < distribution.MinVulkanAPIVersion ||
				!device.HardwareCandidate() {

				continue
			}

			return true
		}
	}

	return false
}

func RuntimeStorageCompatible(
	distribution *RuntimeDistribution,
	compute *ComputeTelemetry,
) bool {
	if distribution == nil ||
		compute == nil ||
		distribution.RequiredDiskBytes <= 0 ||
		compute.DiskTotalBytes == 0 ||
		compute.DiskFreeBytes >
			compute.DiskTotalBytes {
		return false
	}

	return compute.DiskFreeBytes >=
		uint64(distribution.RequiredDiskBytes)
}

func SelectRuntime(
	catalog *RuntimeCatalog,
	compute *ComputeTelemetry,
	operatingSystem string,
	architecture string,
	preferredID string,
) (*RuntimeDistribution, error) {
	if catalog == nil {
		return nil, fmt.Errorf(
			"runtime catalog unavailable",
		)
	}

	var selected *RuntimeDistribution

	for i := range catalog.Runtimes {

		candidate := &catalog.Runtimes[i]

		if !RuntimeHardwareCompatible(
			candidate,
			compute,
			operatingSystem,
			architecture,
		) {
			continue
		}

		// An already verified installation can
		// be reused without installation space.
		if preferredID != "" &&
			candidate.ID == preferredID {
			return candidate, nil
		}

		if !RuntimeStorageCompatible(
			candidate, compute,
		) {
			continue
		}

		if selected == nil ||
			runtimeBackendPriority(candidate.Backend) >
				runtimeBackendPriority(selected.Backend) ||
			(candidate.Backend == selected.Backend &&
				(candidate.CUDAToolkit > selected.CUDAToolkit ||
					(candidate.CUDAToolkit == selected.CUDAToolkit &&
						candidate.DownloadBytes < selected.DownloadBytes))) {

			selected = candidate
		}
	}

	if selected == nil {
		return nil, fmt.Errorf(
			"no compatible runtime available",
		)
	}

	return selected, nil
}

func runtimeBackendPriority(backend string) int {
	switch backend {
	case "CUDA":
		return 2
	case "Vulkan":
		return 1
	default:
		return 0
	}
}
