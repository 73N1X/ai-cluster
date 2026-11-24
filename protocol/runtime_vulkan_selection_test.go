package protocol

import (
	"testing"
	"time"
)

func TestRuntimeVulkanHardwareCompatibility(t *testing.T) {

	distribution := RuntimeDistribution{
		OS:                  "windows",
		Arch:                "amd64",
		Backend:             "Vulkan",
		MinVulkanAPIVersion: VulkanAPIVersion12,
	}

	compute := ComputeTelemetry{
		CUDAInitialized: false,

		Vulkan: &VulkanTelemetry{
			Initialized:        true,
			InstanceAPIVersion: VulkanAPIVersion12,
			MeasuredAt:         time.Now().UTC(),

			Devices: []VulkanDevice{
				{
					UUID:                     "GPU-11111111-2222-3333-4444-555555555555",
					DeviceType:               VulkanDeviceDiscrete,
					APIVersion:               VulkanAPIVersion12,
					ComputeQueue:             true,
					StorageBuffer16BitAccess: true,
					DeviceLocalBytes:         8 * 1024 * 1024 * 1024,
				},
			},
		},
	}

	compatible := func() bool {
		return RuntimeHardwareCompatible(
			&distribution,
			&compute,
			"windows",
			"amd64",
		)
	}

	if !compatible() {
		t.Fatal("Vulkan GPU rejected without CUDA")
	}

	compute.Vulkan.Devices[0].StorageBuffer16BitAccess = false

	if compatible() {
		t.Fatal("Unsupported GPU accepted")
	}

	compute.Vulkan.Devices[0].StorageBuffer16BitAccess = true

	compute.Vulkan.MeasuredAt = time.Now().Add(-time.Hour)

	if compatible() {
		t.Fatal("Expired Vulkan telemetry accepted")
	}

	compute.Vulkan.MeasuredAt = time.Now().UTC()
	compute.Vulkan.Initialized = false

	if compatible() {
		t.Fatal("Uninitialized Vulkan accepted")
	}
}
