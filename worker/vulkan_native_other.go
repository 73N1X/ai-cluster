//go:build !windows || !amd64

package main

import (
	"ai-cluster/protocol"
	"time"
)

func probeVulkan() protocol.VulkanTelemetry {
	return protocol.VulkanTelemetry{
		MeasuredAt: time.Now().UTC(),
		Error:      "Native Vulkan probe unavailable on this platform",
	}
}
