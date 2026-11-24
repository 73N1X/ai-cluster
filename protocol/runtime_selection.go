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
		distribution.Arch != architecture ||
		distribution.Backend != "CUDA" ||
		!compute.CUDAInitialized {
		return false
	}

	now := time.Now()

	if compute.MeasuredAt.IsZero() ||
		now.Sub(compute.MeasuredAt) > 10*time.Minute ||
		compute.MeasuredAt.After(
			now.Add(5*time.Minute),
		) {
		return false
	}

	if compute.CUDADriverAPI <
		distribution.MinCUDADriverAPI {
		return false
	}

	for _, device := range compute.CUDADevices {

		if device.ComputeMajor <
			distribution.MinComputeMajor {
			continue
		}

		// Conservative policy:
		// Blackwell and newer architectures are
		// not assigned pre-CUDA 12.8 distributions.
		if device.ComputeMajor >= 12 &&
			distribution.CUDAToolkit < 12080 {
			continue
		}

		return true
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
			candidate.CUDAToolkit >
				selected.CUDAToolkit ||
			(candidate.CUDAToolkit ==
				selected.CUDAToolkit &&
				candidate.DownloadBytes <
					selected.DownloadBytes) {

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
