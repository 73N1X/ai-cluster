package main

import (
	"ai-cluster/ipc"
	"ai-cluster/protocol"
	"ai-cluster/telemetry/identity"
	"time"
)

func matchAMDLiveSensors(
	uuid string,
	devices []protocol.VulkanDevice,
	sensors []ipc.GPUSensors,
	now time.Time,
) *ipc.GPUSensors {

	normalized := normalizedSensorUUID(uuid)

	if normalized == "" {
		return nil
	}

	var selected protocol.VulkanDevice
	matches := 0

	for _, device := range devices {
		if normalizedSensorUUID(device.UUID) == normalized {
			selected = device
			matches++
		}
	}

	if matches != 1 || selected.VendorID != 0x1002 {
		return nil
	}

	var luid string

	if selected.LUIDValid {

		luid = identity.CanonicalLUID(selected.LUID)

		if luid == "" || selected.NodeMask != 1 {
			return nil
		}

		count := 0

		for _, device := range devices {
			if device.LUIDValid &&
				identity.CanonicalLUID(device.LUID) == luid {
				count++
			}
		}

		if count != 1 {
			return nil
		}
	}

	pci := normalizeLivePCI(selected.PCIBusID)

	pciMatches := 0

	if pci != "" {
		for _, device := range devices {
			if normalizeLivePCI(device.PCIBusID) == pci {
				pciMatches++
			}
		}
	}

	var result *ipc.GPUSensors

	for _, sample := range sensors {

		if sample.Source != "ADLX" ||
			!sensorFresh(sample.MeasuredAt, now) {
			continue
		}

		sensorLUID := identity.CanonicalLUID(
			sample.AdapterLUID,
		)

		sensorPCI := normalizeLivePCI(
			sample.PCIBusID,
		)

		sameLUID := luid != "" &&
			sensorLUID == luid

		samePCI := pci != "" &&
			sensorPCI == pci

		if !sameLUID && !samePCI {
			continue
		}

		if sample.AdapterLUID != "" && sensorLUID == "" {
			return nil
		}

		if luid != "" &&
			sensorLUID != "" &&
			luid != sensorLUID {

			return nil
		}

		if selected.PCIBusID != "" &&
			sample.PCIBusID != "" &&
			!samePCI {

			return nil
		}

		if !sameLUID &&
			(!samePCI || pciMatches != 1) {

			return nil
		}

		if sample.UUID != "" &&
			normalizedSensorUUID(sample.UUID) != normalized {

			return nil
		}

		if result != nil {
			return nil
		}

		copy := sample
		copy.UUID = uuid

		result = &copy
	}

	return result
}
