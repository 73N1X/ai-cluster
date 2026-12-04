package main

import (
	"ai-cluster/ipc"
	"ai-cluster/protocol"
	"ai-cluster/telemetry/identity"
	"math"
	"strings"
	"time"
)

// Called with the live telemetry read lock held.
// This projection never modifies the raw thermal cache.
func (h *hardwareCache) attachAMDMonitor(
	result *ipc.HardwareSnapshot,
	devices []protocol.VulkanDevice,
	now time.Time,
) {

	monitor := h.live.amdMonitor

	if monitor == nil ||
		!sensorFresh(monitor.MeasuredAt, now) ||
		len(devices) != 1 {

		return
	}

	device := devices[0]
	binding := monitor.Identity

	if device.VendorID != 0x1002 ||
		device.DeviceID != binding.DeviceID ||
		!device.LUIDValid ||
		device.NodeMask != binding.NodeMask ||
		identity.CanonicalLUID(device.LUID) != binding.LUID ||
		!strings.EqualFold(device.UUID, binding.UUID) {

		return
	}

	for _, sensor := range monitor.Sensors {

		if !sensorFresh(sensor.Selected.MeasuredAt, now) {
			return
		}

		for _, candidate := range sensor.Candidates {

			if !sensorFresh(candidate.MeasuredAt, now) {
				return
			}
		}
	}

	matches := 0

	for _, gpu := range result.GPUs {

		if strings.EqualFold(gpu.Vendor, "AMD") &&
			strings.EqualFold(gpu.UUID, binding.UUID) {

			matches++
		}
	}

	if matches != 1 {
		return
	}

	for i := range result.GPUs {

		gpu := &result.GPUs[i]

		if !strings.EqualFold(gpu.Vendor, "AMD") ||
			!strings.EqualFold(gpu.UUID, binding.UUID) {

			continue
		}

		var view ipc.GPUSensors

		if gpu.Sensors != nil {

			view = *gpu.Sensors

		} else {

			// Recover the ADLX compatibility fields through
			// the independently reconciled LUID.
			var candidate *ipc.GPUSensors
			count := 0

			for _, raw := range h.live.gpus {

				if raw.Source != "ADLX" ||
					!sensorFresh(raw.MeasuredAt, now) ||
					identity.CanonicalLUID(
						raw.AdapterLUID,
					) != binding.LUID {

					continue
				}

				if raw.UUID != "" &&
					!strings.EqualFold(
						raw.UUID, binding.UUID,
					) {

					continue
				}

				if raw.PCIBusID != "" &&
					normalizeLivePCI(
						raw.PCIBusID,
					) != binding.BDF {

					continue
				}

				copy := raw
				candidate = &copy
				count++
			}

			if count == 1 {

				view = *candidate

			} else {

				view = ipc.GPUSensors{
					Source:     "AMD-Monitor",
					MeasuredAt: monitor.MeasuredAt,
				}
			}

			view.UUID = gpu.UUID
		}

		view.Monitor = monitor

		projectAMDReportedPower(&view, now)

		gpu.Sensors = &view
	}
}

// The legacy Desktop labels this field "Reported power".
// Only the local IPC projection is modified. Raw provider
// observations and thermal policy inputs are untouched.
func projectAMDReportedPower(
	view *ipc.GPUSensors,
	now time.Time,
) {

	if view == nil ||
		view.Source != "ADLX" ||
		view.PowerW != nil ||
		view.Monitor == nil ||
		!sensorFresh(view.MeasuredAt, now) ||
		!sensorFresh(view.Monitor.MeasuredAt, now) {

		return
	}

	var watts float64
	matches := 0

	for _, sensor := range view.Monitor.Sensors {

		if sensor.ID != "gpu.power.asic" {
			continue
		}

		selected := sensor.Selected

		if selected.ID != "gpu.power.asic" ||
			selected.Source != "ADL" ||
			selected.Unit != "W" ||
			!sensorFresh(selected.MeasuredAt, now) ||
			math.IsNaN(selected.Value) ||
			math.IsInf(selected.Value, 0) ||
			selected.Value < 0 ||
			selected.Value > 2000 {

			return
		}

		watts = selected.Value
		matches++
	}

	if matches != 1 {
		return
	}

	view.PowerW = &watts
	view.PowerScope = "asic"
	view.PowerSource = "ADL"
	view.Source = "ADLX + ADL (ASIC power)"
}
