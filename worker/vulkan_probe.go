package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"time"
)

const vulkanProbeArgument = "--internal-vulkan-probe"

func runIsolatedVulkanProbe(
	ctx context.Context,
) protocol.VulkanTelemetry {

	result := protocol.VulkanTelemetry{
		MeasuredAt: time.Now().UTC(),
	}

	executable, err := os.Executable()

	if err != nil {
		result.Error = err.Error()
		return result
	}

	ctx, cancel := context.WithTimeout(
		ctx, computeProbeTimeout,
	)

	defer cancel()

	cmd := exec.CommandContext(
		ctx, executable, vulkanProbeArgument,
	)

	cmd.WaitDelay = 2 * time.Second

	configureProbeProcess(cmd)

	output, err := cmd.Output()

	if ctx.Err() != nil {
		result.Error = fmt.Sprintf(
			"Vulkan probe interrupted: %v",
			ctx.Err(),
		)

		return result
	}

	if err != nil {
		result.Error = fmt.Sprintf(
			"Vulkan probe process failed: %v", err,
		)

		return result
	}

	if len(output) > 64*1024 {
		result.Error = "Vulkan probe response too large"
		return result
	}

	var detected protocol.VulkanTelemetry

	if err := json.Unmarshal(
		output, &detected,
	); err != nil {

		result.Error = fmt.Sprintf(
			"Invalid Vulkan probe response: %v", err,
		)

		return result
	}

	return detected
}
