package main

import (
	"ai-cluster/protocol"
	"fmt"
	"regexp"
	"strconv"
)

var runtimeResultDevicePattern = regexp.MustCompile(
	`^(CUDA|Vulkan)([0-9]+): [^\r\n]+$`,
)

func validateRuntimeJobResult(
	job *protocol.Job,
	result *protocol.JobResult,
) error {
	if result.Throughput != nil {
		return fmt.Errorf(
			"unexpected benchmark result",
		)
	}

	if result.Status == protocol.JobRunning {
		if result.Runtime != nil ||
			result.Error != "" {
			return fmt.Errorf(
				"invalid runtime running state",
			)
		}

		return nil
	}

	runtime := result.Runtime

	if runtime == nil {
		if result.Status == protocol.JobFailed &&
			result.Error != "" {
			return nil
		}

		return fmt.Errorf("missing runtime result")
	}

	if runtime.RuntimeID != job.RuntimeID {
		return fmt.Errorf("runtime identity mismatch")
	}

	if runtime.CatalogSequence != job.CatalogSequence {
		if result.Status != protocol.JobFailed ||
			runtime.CatalogSequence != 0 ||
			runtime.Installed ||
			runtime.Ready {
			return fmt.Errorf(
				"runtime catalog sequence mismatch",
			)
		}
	}

	if runtime.DurationMS < 0 ||
		runtime.DurationMS >
			runtimeJobTimeout.Milliseconds() ||
		len(runtime.Devices) > 32 {
		return fmt.Errorf("invalid runtime result metadata")
	}

	if runtime.Ready &&
		(!runtime.Installed ||
			len(runtime.Devices) == 0) {
		return fmt.Errorf("inconsistent runtime readiness")
	}

	if !runtime.Ready && len(runtime.Devices) != 0 {
		return fmt.Errorf("unexpected runtime devices")
	}

	expectedBackend := "CUDA"

	distribution := masterRuntimeDistribution(job.RuntimeID)

	if distribution != nil {
		expectedBackend = distribution.Backend
	}

	if expectedBackend != "CUDA" &&
		expectedBackend != "Vulkan" {

		return fmt.Errorf("unsupported runtime backend")
	}

	seen := make(map[string]bool)

	for _, device := range runtime.Devices {

		match := runtimeResultDevicePattern.
			FindStringSubmatch(device)

		if len(device) > 256 ||
			len(match) != 3 ||
			match[1] != expectedBackend {

			return fmt.Errorf("invalid runtime device")
		}

		index, err := strconv.Atoi(match[2])

		if err != nil || index < 0 || index >= 32 {
			return fmt.Errorf("invalid runtime device index")
		}

		identity := fmt.Sprintf("%s%d", match[1], index)

		if seen[identity] {
			return fmt.Errorf("duplicate runtime device")
		}

		seen[identity] = true
	}

	switch result.Status {

	case protocol.JobCompleted:
		if !runtime.Installed ||
			!runtime.Ready ||
			result.Error != "" {
			return fmt.Errorf("incomplete runtime provisioning")
		}

	case protocol.JobFailed:
		if result.Error == "" ||
			runtime.Ready {
			return fmt.Errorf("invalid runtime failure")
		}

	default:
		return fmt.Errorf("invalid runtime job status")
	}

	return nil
}
