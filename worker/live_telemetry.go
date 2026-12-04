package main

import (
	"ai-cluster/ipc"
	"ai-cluster/protocol"
	"ai-cluster/telemetry/igcl"
	"context"
	"strings"
	"sync"
	"time"
)

const liveSensorMaxAge = 10 * time.Second

type liveSensorCache struct {
	systemHardware *ipc.SystemHardwareSnapshot
	igcl           []igcl.Record
	nvapi          []ipc.GPUSensors
	amdMonitor     *ipc.GPUMonitorSnapshot
	activity       *ipc.GPUActivitySnapshot
	mu             sync.RWMutex

	system *ipc.SystemSensors
	gpus   []ipc.GPUSensors
}

func sensorPtr[T any](v T) *T {
	return &v
}

func sensorFresh(
	timestamp string,
	now time.Time,
) bool {

	measured, err := time.Parse(
		time.RFC3339Nano,
		timestamp,
	)

	if err != nil || measured.After(now) {
		return false
	}

	return now.Sub(measured) <= liveSensorMaxAge
}

func normalizedSensorUUID(v string) string {
	return strings.ToLower(strings.TrimSpace(v))
}

// Match exclusively by stable UUID. An ambiguous
// match must never be assigned to a different GPU.
func matchGPUSensors(
	uuid string,
	records []ipc.GPUSensors,
	now time.Time,
) *ipc.GPUSensors {

	uuid = normalizedSensorUUID(uuid)

	if uuid == "" {
		return nil
	}

	var result *ipc.GPUSensors

	for _, record := range records {

		if normalizedSensorUUID(record.UUID) != uuid ||
			!sensorFresh(record.MeasuredAt, now) {

			continue
		}

		if result != nil {
			return nil
		}

		copy := record
		result = &copy
	}

	return result
}

type cpuTimeSample struct {
	Idle   uint64
	Kernel uint64
	User   uint64
}

// Windows kernel time includes idle time.
func cpuLoadBetween(
	previous cpuTimeSample,
	current cpuTimeSample,
) *float64 {

	if current.Idle < previous.Idle ||
		current.Kernel < previous.Kernel ||
		current.User < previous.User {

		return nil
	}

	idle := current.Idle - previous.Idle
	kernel := current.Kernel - previous.Kernel
	user := current.User - previous.User

	total := kernel + user

	if total == 0 ||
		total < kernel ||
		idle > total {

		return nil
	}

	return sensorPtr(
		100 * float64(total-idle) / float64(total),
	)
}

func (h *hardwareCache) attachLiveTelemetry(
	result *ipc.HardwareSnapshot,
) {

	if h == nil || result == nil {
		return
	}

	h.live.mu.RLock()
	defer h.live.mu.RUnlock()

	now := time.Now().UTC()

	if h.live.system != nil &&
		sensorFresh(h.live.system.MeasuredAt, now) {

		copy := *h.live.system
		if h.live.activity != nil &&
			sensorFresh(
				h.live.activity.MeasuredAt,
				now,
			) {
			activity := *h.live.activity
			copy.GPUActivity = &activity
		}

		if hardware := h.live.systemHardware; hardware != nil &&
			sensorFresh(hardware.MeasuredAt, now) {

			snapshot := *hardware

			if snapshot.CPU != nil &&
				!sensorFresh(snapshot.CPU.MeasuredAt, now) {

				snapshot.CPU = nil
			}

			if snapshot.Inventory != nil {

				measured, err := time.Parse(
					time.RFC3339Nano,
					snapshot.Inventory.MeasuredAt,
				)

				if err != nil ||
					measured.After(now) ||
					now.Sub(measured) > 90*time.Second {

					snapshot.Inventory = nil
				}
			}

			snapshot.Storage = freshSystemStorage(
				snapshot.Storage, now,
			)

			if snapshot.CPU != nil ||
				snapshot.Inventory != nil ||
				snapshot.Storage != nil {

				copy.Hardware = &snapshot
			}
		}

		result.System = &copy

		if result.Compute != nil {
			result.Compute.CPULoadPct = copy.CPULoadPct
			result.Compute.RAMUsedMB = copy.RAMUsedMB
			result.Compute.RAMTotalMB = copy.RAMTotalMB
		}
	}

	h.mu.RLock()

	var vulkanDevices []protocol.VulkanDevice

	if h.vulkan != nil &&
		time.Since(h.vulkan.MeasuredAt) <= 10*time.Minute {

		vulkanDevices = append(
			vulkanDevices,
			h.vulkan.Devices...,
		)
	}

	h.mu.RUnlock()

	for i := range result.GPUs {

		gpu := &result.GPUs[i]

		gpu.Sensors = matchGPUSensors(
			gpu.UUID,
			h.live.gpus,
			now,
		)

		if gpu.Sensors == nil &&
			strings.EqualFold(gpu.Vendor, "AMD") {

			gpu.Sensors = matchAMDLiveSensors(
				gpu.UUID,
				vulkanDevices,
				h.live.gpus,
				now,
			)
		}
	}
	h.attachAMDMonitor(result, vulkanDevices, now)
	h.attachNVAPIMonitor(result, vulkanDevices, now)
	h.attachIGCLMonitor(result, vulkanDevices, now)
}

func runLiveSensorService(
	ctx context.Context,
	cache *liveSensorCache,
) {

	go runSystemSensorLoop(ctx, cache)
	go runSystemHardwareLoop(ctx, cache)
	go runGPUSensorLoop(ctx, cache)
	go runAMDMonitorLoop(ctx, cache)
	go runNVAPIMonitorLoop(ctx, cache)
	go runIGCLMonitorLoop(ctx, cache)
}

// PCI addresses may be returned with an explicit domain.
// ADLX exposes bus/device/function without a domain.
// Only domain zero is accepted for this correspondence.
func normalizeLivePCI(value string) string {

	value = strings.ToLower(strings.TrimSpace(value))

	if strings.HasPrefix(value, "00000000:") {
		value = strings.TrimPrefix(value, "00000000:")
	} else if strings.HasPrefix(value, "0000:") {
		value = strings.TrimPrefix(value, "0000:")
	}

	if len(value) != 7 ||
		value[2] != ':' ||
		value[5] != '.' {

		return ""
	}

	for i, ch := range value {

		if i == 2 || i == 5 {
			continue
		}

		if !strings.ContainsRune("0123456789abcdef", ch) {
			return ""
		}
	}

	if value[3] > '1' || value[6] > '7' {
		return ""
	}

	return value
}

func freshSystemStorage(
	storage *ipc.StorageHardwareSnapshot,
	now time.Time,
) *ipc.StorageHardwareSnapshot {

	if storage == nil {
		return nil
	}

	measured, err := time.Parse(
		time.RFC3339Nano,
		storage.MeasuredAt,
	)

	if err != nil ||
		measured.After(now) ||
		now.Sub(measured) > 45*time.Second {

		return nil
	}

	return storage
}
