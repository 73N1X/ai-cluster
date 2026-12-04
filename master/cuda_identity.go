package main

import (
	"ai-cluster/protocol"
	"strings"
)

func normalizeCUDADeviceIdentity(
	device *protocol.CUDADevice,
) {

	if device == nil {
		return
	}

	device.LUID = strings.ToLower(device.LUID)

	device.PCIBusID = strings.ToLower(
		device.PCIBusID,
	)

	if !device.LUIDValid ||
		device.NodeMask == 0 ||
		device.LUID == "0000000000000000" ||
		!vulkanLUIDPattern.MatchString(device.LUID) {

		device.LUIDValid = false
		device.LUID = ""
		device.NodeMask = 0
	}

	if !vulkanPCIPattern.MatchString(
		device.PCIBusID,
	) {

		device.PCIBusID = ""
	}
}
