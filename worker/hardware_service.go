package main

import (
	"ai-cluster/protocol"
	"context"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type hardwareCache struct {
	live   liveSensorCache
	vulkan *protocol.VulkanTelemetry

	mu sync.RWMutex

	gpus          []protocol.GPU
	gpuMeasuredAt time.Time

	compute *protocol.ComputeTelemetry

	diskFree       uint64
	diskTotal      uint64
	diskError      string
	diskMeasuredAt time.Time
}

func (h *hardwareCache) snapshot() (
	[]protocol.GPU,
	*protocol.ComputeTelemetry,
) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	var gpus []protocol.GPU

	if time.Since(h.gpuMeasuredAt) <= 90*time.Second {
		gpus = append([]protocol.GPU{}, h.gpus...)
	}

	if h.compute == nil {
		return gpus, nil
	}

	compute := *h.compute

	compute.CUDADevices = append(
		[]protocol.CUDADevice(nil),
		h.compute.CUDADevices...,
	)

	compute.DiskFreeBytes = h.diskFree
	compute.DiskTotalBytes = h.diskTotal

	if !h.diskMeasuredAt.IsZero() &&
		time.Since(h.diskMeasuredAt) > 90*time.Second {

		compute.DiskFreeBytes = 0
		compute.DiskTotalBytes = 0

		appendComputeError(
			&compute,
			"Disk telemetry expired",
		)
	}

	if h.diskError != "" {
		appendComputeError(&compute, h.diskError)
	}

	if time.Since(compute.MeasuredAt) > 10*time.Minute {
		compute.CUDAInitialized = false
		compute.CUDADevices = nil

		appendComputeError(
			&compute,
			"CUDA telemetry expired",
		)
	}

	if h.vulkan != nil {

		vulkan := *h.vulkan

		vulkan.Devices = append(
			[]protocol.VulkanDevice(nil),
			h.vulkan.Devices...,
		)

		if time.Since(vulkan.MeasuredAt) > 10*time.Minute {
			vulkan.Initialized = false
			vulkan.Devices = nil
			vulkan.Error = "Vulkan telemetry expired"
		}

		compute.Vulkan = &vulkan
	}

	health := snapshotRuntimeHealth()

	compute.RuntimeReady =
		health.Ready

	compute.RuntimeVersion = ""
	compute.RuntimeID = ""
	compute.RuntimeMeasuredAt = nil

	if compute.RuntimeReady {
		measured := health.MeasuredAt

		compute.RuntimeVersion = health.Version
		compute.RuntimeID = health.ID
		compute.RuntimeMeasuredAt = &measured
	}

	compute.RuntimeRecoveryPending = !runtimeRecoveryComplete.Load()

	compute.Runtimes = snapshotInstalledRuntimeHealth()

	compute.ModelRecoveryPending =
		!modelRecoveryComplete.Load()

	compute.Models = snapshotModelHealth()

	compute.Engines = snapshotInferenceEngines()

	return gpus, &compute
}

func (h *hardwareCache) refreshGPUs() {
	gpus := detectGPUs()

	h.mu.Lock()
	h.gpus = gpus
	h.gpuMeasuredAt = time.Now().UTC()
	h.mu.Unlock()

	for _, gpu := range gpus {
		log.Printf(
			"GPU: %s | VRAM: %d/%d MiB",
			gpu.Name,
			gpu.VRAMFreeMB,
			gpu.VRAMTotalMB,
		)
	}
}

func (h *hardwareCache) refreshCUDA(
	ctx context.Context,
) {
	result := runIsolatedCUDAProbe(ctx)

	if ctx.Err() != nil {
		return
	}

	h.mu.Lock()
	h.compute = &result
	h.mu.Unlock()

	if !result.CUDAInitialized {
		log.Printf("CUDA probe: %s", result.Error)
		return
	}

	log.Printf(
		"CUDA initialized | Driver API: %d | Devices: %d",
		result.CUDADriverAPI,
		len(result.CUDADevices),
	)

	for _, device := range result.CUDADevices {
		log.Printf(
			"CUDA device %d: %s | SM %d.%d | UUID: %s",
			device.Index,
			device.Name,
			device.ComputeMajor,
			device.ComputeMinor,
			device.UUID,
		)
	}
}

func (h *hardwareCache) refreshVulkan(ctx context.Context) {

	result := runIsolatedVulkanProbe(ctx)

	if ctx.Err() != nil {
		return
	}

	h.mu.Lock()
	h.vulkan = &result
	h.mu.Unlock()

	if !result.Initialized {
		log.Printf("Vulkan probe: %s", result.Error)
		return
	}

	log.Printf(
		"Vulkan initialized | API: %d | Devices: %d",
		result.InstanceAPIVersion,
		len(result.Devices),
	)

	for _, device := range result.Devices {

		log.Printf(
			"Vulkan device %d: %s | UUID: %s | Vendor: 0x%04x | Memory: %d MiB | Budget available: %d MiB | Candidate: %t",
			device.Index,
			device.Name,
			device.UUID,
			device.VendorID,
			device.DeviceLocalBytes/1048576,
			device.AvailableBudgetBytes/1048576,
			device.HardwareCandidate(),
		)
	}
}

func (h *hardwareCache) refreshDisk(dir string) {
	models := filepath.Join(dir, "models")

	var free, total uint64
	var message string

	err := os.MkdirAll(models, 0700)

	if err == nil {
		free, total, err = diskSpace(models)
	}

	if err != nil {
		message = "Disk telemetry: " + err.Error()
	}

	h.mu.Lock()
	h.diskFree = free
	h.diskTotal = total
	h.diskError = message
	h.diskMeasuredAt = time.Now().UTC()
	h.mu.Unlock()
}

func runHardwareLoop(
	ctx context.Context,
	interval time.Duration,
	refresh func(),
) {
	for ctx.Err() == nil {
		refresh()

		timer := time.NewTimer(interval)

		select {
		case <-ctx.Done():
			timer.Stop()
			return

		case <-timer.C:
		}
	}
}

func startHardwareService(
	ctx context.Context,
	dir string,
) *hardwareCache {
	cache := &hardwareCache{}

	runLiveSensorService(ctx, &cache.live)

	startAdaptiveResourcePolicy(ctx, cache)

	go runHardwareLoop(
		ctx,
		5*time.Minute,
		func() {
			cache.refreshVulkan(ctx)
		},
	)

	go runHardwareLoop(
		ctx,
		30*time.Second,
		cache.refreshGPUs,
	)

	go runHardwareLoop(
		ctx,
		5*time.Minute,
		func() {
			cache.refreshCUDA(ctx)
		},
	)

	go runHardwareLoop(
		ctx,
		30*time.Second,
		func() {
			cache.refreshDisk(dir)
		},
	)

	go runHardwareLoop(
		ctx,
		5*time.Minute,
		func() {
			refreshRuntimeHealth(ctx, dir)
		},
	)

	go runModelHealthLoop(ctx, dir)

	return cache
}
