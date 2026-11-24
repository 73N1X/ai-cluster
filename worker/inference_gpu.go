package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"strconv"
	"strings"
)

const inferenceMiB uint64 = 1024 * 1024

type inferenceGPUSelection struct {
	PCIBusID string

	LUID      string
	LUIDValid bool
	NodeMask  uint32

	Backend string

	VulkanDriverVersion uint32
	VulkanDriverUUID    string

	DriverAPI int

	Index int
	UUID  string
	Name  string

	TotalBytes    uint64
	FreeBytes     uint64
	RequiredBytes uint64
}

func estimateInferenceVRAM(
	model *protocol.ModelDistribution,
	contextTokens int,
) uint64 {
	// Initial conservative estimate.
	// Actual allocations will be measured during inference.
	weights := uint64(model.DownloadBytes)

	workingMemory := 768 * inferenceMiB

	contextMemory := uint64(
		contextTokens,
	) * 128 * 1024

	return weights + workingMemory + contextMemory
}

func selectInferenceGPU(
	resources *inferenceResources,
	compute *protocol.ComputeTelemetry,
	gpus []protocol.GPU,
	contextTokens int,
) (*inferenceGPUSelection, error) {
	return selectRequestedInferenceGPU(
		resources, compute, gpus, contextTokens, "",
	)
}

func selectRequestedInferenceGPU(
	resources *inferenceResources,
	compute *protocol.ComputeTelemetry,
	gpus []protocol.GPU,
	contextTokens int,
	requestedUUID string,
) (*inferenceGPUSelection, error) {

	if resources == nil ||
		resources.Runtime == nil ||
		resources.Model == nil ||
		compute == nil {
		return nil, fmt.Errorf(
			"missing GPU selection resources",
		)
	}

	if contextTokens < protocol.MinInferenceContext ||
		contextTokens > protocol.MaxInferenceContext ||
		contextTokens > resources.Model.ContextTokens {
		return nil, fmt.Errorf(
			"invalid GPU context configuration",
		)
	}

	distribution := resources.Runtime

	if !compute.CUDAInitialized ||
		compute.CUDADriverAPI <
			distribution.MinCUDADriverAPI {
		return nil, fmt.Errorf(
			"CUDA driver unavailable or incompatible",
		)
	}

	required := estimateInferenceVRAM(
		resources.Model,
		contextTokens,
	)

	if requestedUUID != "" {

		matches := 0

		for _, device := range compute.CUDADevices {

			if strings.EqualFold(
				device.UUID, requestedUUID,
			) {
				matches++
			}
		}

		if matches != 1 {

			return nil, fmt.Errorf(
				"CUDA device identity missing or ambiguous",
			)
		}
	}

	var selected *inferenceGPUSelection

	for _, device := range compute.CUDADevices {

		if requestedUUID != "" &&
			!strings.EqualFold(device.UUID, requestedUUID) {
			continue
		}

		if device.ComputeMajor <
			distribution.MinComputeMajor {
			continue
		}

		if device.ComputeMajor >= 12 &&
			distribution.CUDAToolkit < 12080 {
			continue
		}

		for _, gpu := range gpus {

			if device.UUID == "" ||
				!strings.EqualFold(
					gpu.UUID, device.UUID,
				) {
				continue
			}

			if !strings.EqualFold(
				gpu.Backend, "CUDA",
			) {
				continue
			}

			if gpu.VRAMFreeMB <= 0 ||
				gpu.VRAMFreeMB > gpu.VRAMTotalMB {
				continue
			}

			free := uint64(
				gpu.VRAMFreeMB,
			) * inferenceMiB

			if free > device.MemoryBytes {
				free = device.MemoryBytes
			}

			if free < required {
				continue
			}

			candidate := &inferenceGPUSelection{
				Backend: "CUDA",

				PCIBusID: device.PCIBusID,

				LUID:      device.LUID,
				LUIDValid: device.LUIDValid,
				NodeMask:  device.NodeMask,

				DriverAPI: compute.CUDADriverAPI,

				Index: device.Index,
				UUID:  device.UUID,
				Name:  device.Name,

				TotalBytes:    device.MemoryBytes,
				FreeBytes:     free,
				RequiredBytes: required,
			}

			if selected == nil ||
				candidate.FreeBytes >
					selected.FreeBytes {
				selected = candidate
			}
		}
	}

	if selected == nil {
		return nil, fmt.Errorf(
			"no compatible CUDA device with sufficient free VRAM; estimated requirement=%d MiB",
			required/inferenceMiB,
		)
	}

	return selected, nil
}

func acquireInferenceGPU(
	ctx context.Context,
	resources *inferenceResources,
	contextTokens int,
	requestedUUID string,
) (*inferenceGPUSelection, error) {

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if resources == nil || resources.Runtime == nil {
		return nil, fmt.Errorf("runtime unavailable")
	}

	switch resources.Runtime.Backend {

	case "Vulkan":

		telemetry := runIsolatedVulkanProbe(ctx)

		if err := ctx.Err(); err != nil {
			return nil, err
		}

		return selectVulkanInferenceGPU(
			resources,
			&telemetry,
			contextTokens,
			requestedUUID,
		)

	case "CUDA":
		// Existing CUDA acquisition continues below.

	default:
		return nil, fmt.Errorf(
			"unsupported inference backend",
		)
	}

	compute := runIsolatedCUDAProbe(ctx)

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	gpus := detectGPUs()

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return selectRequestedInferenceGPU(
		resources,
		&compute,
		gpus,
		contextTokens,
		requestedUUID,
	)
}

func inferenceProcessEnvironment(
	directory string,
	gpu *inferenceGPUSelection,
) []string {
	environment := runtimeProbeEnvironment(
		directory,
	)

	if gpu.Backend == "Vulkan" {

		return append(
			environment,
			"GGML_VK_VISIBLE_DEVICES="+
				strconv.Itoa(gpu.Index),
		)
	}

	environment = append(
		environment,
		"CUDA_DEVICE_ORDER=PCI_BUS_ID",
		"CUDA_VISIBLE_DEVICES="+gpu.UUID,
	)

	return environment
}
