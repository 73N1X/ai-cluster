package protocol

import "reflect"

const PerformanceBasicV1 = "basic-v1"

func PerformanceBenchmarkRequest(
	profile string,
	gpuUUID string,
	runtimeID string,
	driverAPI int,
) (*InferenceRequest, bool) {

	if profile != PerformanceBasicV1 ||
		!ValidInferenceGPUUUID(gpuUUID) ||
		runtimeID == "" ||
		len(runtimeID) > 128 ||
		driverAPI <= 0 ||
		driverAPI > 100000 {
		return nil, false
	}

	return &InferenceRequest{
		BenchmarkProfile:   profile,
		BenchmarkRuntimeID: runtimeID,
		BenchmarkDriverAPI: driverAPI,

		GPUUUID: gpuUUID,

		Prompt: "Write a complete Go implementation of a " +
			"concurrent in-memory key-value store with mutex " +
			"protection, Get, Set, Delete, Exists, Len, Clear, " +
			"Keys and Snapshot methods. Include explanatory " +
			"comments and a complete usage example.",

		ContextTokens: 1024,
		MaxTokens:     256,
		Temperature:   0,
	}, true
}

func ValidPerformanceBenchmark(
	request *InferenceRequest,
) bool {

	if request == nil {
		return false
	}

	if request.BenchmarkProfile == "" {
		return request.BenchmarkRuntimeID == "" &&
			request.BenchmarkDriverAPI == 0 &&
			request.BenchmarkVulkanDriverUUID == "" &&
			request.BenchmarkVulkanDriverVersion == 0
	}

	if request.Backend == "Vulkan" {

		if request.BenchmarkDriverAPI <= 0 ||
			uint64(request.BenchmarkDriverAPI) > uint64(^uint32(0)) {

			return false
		}

		expected, ok := PerformanceVulkanBenchmarkRequest(
			request.BenchmarkProfile,
			request.GPUUUID,
			request.BenchmarkRuntimeID,
			uint32(request.BenchmarkDriverAPI),
			request.BenchmarkVulkanDriverUUID,
			request.BenchmarkVulkanDriverVersion,
		)

		return ok && reflect.DeepEqual(expected, request)
	}

	expected, ok := PerformanceBenchmarkRequest(
		request.BenchmarkProfile,
		request.GPUUUID,
		request.BenchmarkRuntimeID,
		request.BenchmarkDriverAPI,
	)

	return ok && reflect.DeepEqual(expected, request)
}
