package main

import (
	"ai-cluster/ipc"
	"ai-cluster/protocol"
	"ai-cluster/telemetry/identity"

	"sort"
	"strings"
	"time"
)

func (h *hardwareCache) attachIGCLMonitor(
	result *ipc.HardwareSnapshot,
	devices []protocol.VulkanDevice,
	now time.Time,
) {

	if len(h.live.igcl) != 1 {
		return
	}

	record := h.live.igcl[0]
	sample := record.Sensors

	luid := identity.CanonicalLUID(
		sample.AdapterLUID,
	)

	if luid == "" ||
		sample.Source != "IGCL" ||
		!sensorFresh(sample.MeasuredAt, now) {

		return
	}

	var selected protocol.VulkanDevice
	count := 0

	for _, device := range devices {

		if device.LUIDValid &&
			identity.CanonicalLUID(device.LUID) == luid {

			selected = device
			count++
		}
	}

	if count != 1 ||
		selected.VendorID != 0x8086 ||
		selected.DeviceID != record.DeviceID ||
		selected.NodeMask != 1 {

		return
	}

	uuid := normalizedSensorUUID(selected.UUID)

	if uuid == "" {
		return
	}

	count = 0

	for _, device := range devices {

		if normalizedSensorUUID(device.UUID) == uuid {
			count++
		}
	}

	if count != 1 {
		return
	}

	count = 0

	for _, gpu := range result.GPUs {

		if normalizedSensorUUID(gpu.UUID) == uuid {
			count++
		}
	}

	if count != 1 {
		return
	}

	readings := sample.MonitorReadings()

	if len(readings) == 0 {
		return
	}

	monitor := &ipc.GPUMonitorSnapshot{
		Identity: identity.Binding{
			UUID:      selected.UUID,
			LUID:      luid,
			VendorID:  selected.VendorID,
			DeviceID:  selected.DeviceID,
			NodeMask:  selected.NodeMask,
			Providers: []string{"Vulkan", "IGCL"},
		},
		MeasuredAt: sample.MeasuredAt,
		Sources:    []string{"IGCL"},
	}

	for _, reading := range readings {

		observation := ipc.MonitorObservation{
			ID:         reading.ID,
			Unit:       reading.Unit,
			Value:      reading.Value,
			Source:     "IGCL",
			MeasuredAt: sample.MeasuredAt,
		}

		monitor.Sensors = append(
			monitor.Sensors,
			ipc.MonitorSensor{
				ID:       reading.ID,
				Selected: observation,
				Candidates: []ipc.MonitorObservation{
					observation,
				},
			},
		)
	}

	sort.Slice(
		monitor.Sensors,
		func(i, j int) bool {
			return monitor.Sensors[i].ID <
				monitor.Sensors[j].ID
		},
	)

	for i := range result.GPUs {

		gpu := &result.GPUs[i]

		if !strings.EqualFold(gpu.Vendor, "Intel") ||
			normalizedSensorUUID(gpu.UUID) != uuid {

			continue
		}

		view := ipc.GPUSensors{
			UUID:        gpu.UUID,
			AdapterLUID: luid,
			Source:      "IGCL",
			MeasuredAt:  sample.MeasuredAt,
		}

		if gpu.Sensors != nil {
			view = *gpu.Sensors
		}

		view.Monitor = monitor

		gpu.Sensors = &view
	}
}
