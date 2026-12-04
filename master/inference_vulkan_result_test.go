package main

import (
	"ai-cluster/protocol"
	"testing"
)

func TestVulkanInferenceResultValidation(t *testing.T) {

	previous := masterRuntimeCatalog

	defer func() {
		masterRuntimeCatalog = previous
	}()

	const gib = uint64(1024 * 1024 * 1024)
	const mib = uint64(1024 * 1024)

	const runtimeID = "llama-b12674-vulkan-win-amd64"
	const uuid = "GPU-11111111-2222-3333-4444-555555555555"

	masterRuntimeCatalog = &protocol.RuntimeCatalog{
		Sequence: 3,

		Runtimes: []protocol.RuntimeDistribution{
			{
				ID:                  runtimeID,
				Backend:             "Vulkan",
				MinVulkanAPIVersion: protocol.VulkanAPIVersion12,
			},
		},
	}

	job := protocol.Job{
		CatalogSequence: 1,

		Inference: &protocol.InferenceRequest{
			Backend:   "Vulkan",
			RuntimeID: runtimeID,
			GPUUUID:   uuid,
		},
	}

	valid := protocol.InferenceResult{
		Backend:   "Vulkan",
		RuntimeID: runtimeID,
		GPUUUID:   uuid,

		VulkanAPIVersion: protocol.VulkanAPIVersion12,

		VulkanDriverVersion: 123456,

		VulkanDriverUUID: "1234567890abcdef1234567890abcdef",

		VRAMTotalBytes:      8 * gib,
		VRAMFreeBeforeBytes: 7 * gib,
		VRAMEstimatedBytes:  5 * gib,

		VulkanModelBufferBytes:   4 * gib,
		VulkanKVBufferBytes:      56 * mib,
		VulkanComputeBufferBytes: 35 * mib,

		ModelCatalogSequence: 1,
	}

	if err := validateVulkanInferenceResult(
		&job,
		&valid,
	); err != nil {

		t.Fatal(err)
	}

	warm := valid

	warm.EngineReused = true
	warm.StartupMS = 0
	warm.EngineAgeMS = 15000

	if err := validateVulkanInferenceResult(
		&job, &warm,
	); err != nil {
		t.Fatal("Valid warm Vulkan result rejected:", err)
	}

	cases := map[string]func(*protocol.InferenceResult){

		"Warm engine with startup": func(r *protocol.InferenceResult) {
			r.EngineReused = true
			r.EngineAgeMS = 15000
			r.StartupMS = 2000
		},

		"Warm engine without age": func(r *protocol.InferenceResult) {
			r.EngineReused = true
			r.StartupMS = 0
			r.EngineAgeMS = 0
		},

		"Wrong backend": func(r *protocol.InferenceResult) {
			r.Backend = "CUDA"
		},

		"Wrong runtime": func(r *protocol.InferenceResult) {
			r.RuntimeID = "unauthorized"
		},

		"Wrong GPU": func(r *protocol.InferenceResult) {
			r.GPUUUID =
				"GPU-aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
		},

		"Invalid API": func(r *protocol.InferenceResult) {
			r.VulkanAPIVersion = 1
		},

		"Invalid driver UUID": func(r *protocol.InferenceResult) {
			r.VulkanDriverUUID = "invalid"
		},

		"Mixed CUDA metrics": func(r *protocol.InferenceResult) {
			r.CUDADriverAPI = 13040
		},

		"Missing model allocation": func(r *protocol.InferenceResult) {
			r.VulkanModelBufferBytes = 0
		},

		"Excessive allocations": func(r *protocol.InferenceResult) {
			r.VulkanKVBufferBytes = 7 * gib
		},

		"Incorrect catalog": func(r *protocol.InferenceResult) {
			r.ModelCatalogSequence = 2
		},

		"Invalid memory capacity": func(r *protocol.InferenceResult) {
			r.VRAMTotalBytes = 0
		},

		"Insufficient initial memory": func(r *protocol.InferenceResult) {
			r.VRAMFreeBeforeBytes = gib
		},
	}

	for name, modify := range cases {

		t.Run(name, func(t *testing.T) {

			candidate := valid

			modify(&candidate)

			if err := validateVulkanInferenceResult(
				&job,
				&candidate,
			); err == nil {

				t.Fatal("Invalid Vulkan result accepted")
			}
		})
	}
}
