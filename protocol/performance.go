package protocol

import "reflect"

const PerformanceBasicV1 = "basic-v1"

func PerformanceBenchmarkRequest(
	profile string,
	gpuUUID string,
	runtimeID string,
	driverAPI int,
) (*InferenceRequest, bool) {

	workload, supported := FindPerformanceWorkload(profile)

	if !supported ||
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

		Prompt: performanceWorkloadPrompt(workload),

		ContextTokens: workload.ContextTokens,
		MaxTokens:     workload.MaxTokens,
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
