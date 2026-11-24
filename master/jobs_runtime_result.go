package main

import (
	"ai-cluster/protocol"
	"fmt"
	"regexp"
)

var runtimeResultDevicePattern = regexp.MustCompile(
	`^CUDA[0-9]+: [^\r\n]+$`,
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

	seen := make(map[string]bool)

	for _, device := range runtime.Devices {
		if len(device) > 256 ||
			!runtimeResultDevicePattern.MatchString(device) ||
			seen[device] {
			return fmt.Errorf("invalid runtime device")
		}

		seen[device] = true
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
