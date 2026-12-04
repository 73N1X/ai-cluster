package main

import (
	"ai-cluster/protocol"
	"strings"
)

func inferenceDeviceCompatible(
	node *protocol.Node,
	request *protocol.InferenceRequest,
) bool {

	if node == nil || request == nil {
		return false
	}

	if request.GPUUUID == "" {
		return true
	}

	if node.Capabilities == nil ||
		!node.Capabilities.GPUSelection ||
		node.Compute == nil ||
		!node.Compute.CUDAInitialized ||
		!protocol.ValidInferenceGPUUUID(request.GPUUUID) {
		return false
	}

	for _, device := range node.Compute.CUDADevices {
		if strings.EqualFold(
			device.UUID,
			request.GPUUUID,
		) {
			return true
		}
	}

	return false
}
