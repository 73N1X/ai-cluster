package protocol

import (
	"regexp"
	"strings"
)

var performanceVulkanDriverPattern = regexp.MustCompile(
	`(?i)^[0-9a-f]{32}$`,
)

func PerformanceVulkanBenchmarkRequest(
	profile string,
	gpuUUID string,
	runtimeID string,
	apiVersion uint32,
	driverUUID string,
	driverVersion uint32,
) (*InferenceRequest, bool) {

	if apiVersion < VulkanAPIVersion12 ||
		apiVersion>>29 != 0 ||
		!performanceVulkanDriverPattern.MatchString(driverUUID) ||
		driverUUID == "00000000000000000000000000000000" {

		return nil, false
	}

	// Preserve exactly the existing benchmark workload.
	request, ok := PerformanceBenchmarkRequest(
		profile,
		gpuUUID,
		runtimeID,
		1,
	)

	if !ok {
		return nil, false
	}

	request.Backend = "Vulkan"
	request.RuntimeID = runtimeID

	request.BenchmarkDriverAPI = int(apiVersion)
	request.BenchmarkVulkanDriverUUID = strings.ToLower(driverUUID)
	request.BenchmarkVulkanDriverVersion = driverVersion

	return request, true
}
