package protocol

import "testing"

func TestVulkanHardwareCandidate(t *testing.T) {

	valid := VulkanDevice{
		UUID: "GPU-11111111-2222-3333-4444-555555555555",

		APIVersion: VulkanAPIVersion12,
		DeviceType: VulkanDeviceDiscrete,

		ComputeQueue:             true,
		StorageBuffer16BitAccess: true,

		DeviceLocalBytes: 8 * 1024 * 1024 * 1024,
	}

	if !valid.HardwareCandidate() {
		t.Fatal("Compatible Vulkan GPU rejected")
	}

	cases := map[string]func(*VulkanDevice){
		"Old Vulkan API": func(d *VulkanDevice) {
			d.APIVersion = 1 << 22
		},

		"Integrated GPU": func(d *VulkanDevice) {
			d.DeviceType = VulkanDeviceIntegrated
		},

		"CPU device": func(d *VulkanDevice) {
			d.DeviceType = VulkanDeviceCPU
		},

		"Missing compute queue": func(d *VulkanDevice) {
			d.ComputeQueue = false
		},

		"Missing 16-bit storage": func(d *VulkanDevice) {
			d.StorageBuffer16BitAccess = false
		},

		"Missing memory": func(d *VulkanDevice) {
			d.DeviceLocalBytes = 0
		},

		"Missing identity": func(d *VulkanDevice) {
			d.UUID = ""
		},
	}

	for name, modify := range cases {
		t.Run(name, func(t *testing.T) {
			device := valid

			modify(&device)

			if device.HardwareCandidate() {
				t.Fatal("Incompatible device accepted")
			}
		})
	}
}
