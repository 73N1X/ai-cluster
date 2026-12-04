package protocol

import "time"

const (
	VulkanAPIVersion12 uint32 = (1 << 22) | (2 << 12)

	VulkanDeviceOther      uint32 = 0
	VulkanDeviceIntegrated uint32 = 1
	VulkanDeviceDiscrete   uint32 = 2
	VulkanDeviceVirtual    uint32 = 3
	VulkanDeviceCPU        uint32 = 4
)

type VulkanTelemetry struct {
	Initialized bool `json:"initialized"`

	InstanceAPIVersion uint32 `json:"instance_api_version"`

	Devices []VulkanDevice `json:"devices,omitempty"`

	Error string `json:"error,omitempty"`

	MeasuredAt time.Time `json:"measured_at"`
}

type VulkanDevice struct {
	StorageBuffer16BitAccess bool `json:"storage_buffer_16bit_access"`

	Index int `json:"index"`

	UUID       string `json:"uuid"`
	DriverUUID string `json:"driver_uuid"`

	LUID      string `json:"luid,omitempty"`
	LUIDValid bool   `json:"luid_valid"`
	NodeMask  uint32 `json:"node_mask,omitempty"`

	Name string `json:"name"`

	VendorID uint32 `json:"vendor_id"`
	DeviceID uint32 `json:"device_id"`

	DeviceType uint32 `json:"device_type"`

	APIVersion    uint32 `json:"api_version"`
	DriverVersion uint32 `json:"driver_version"`

	ComputeQueue bool `json:"compute_queue"`

	DeviceLocalBytes uint64 `json:"device_local_bytes"`

	MemoryBudgetSupported bool `json:"memory_budget_supported"`

	MemoryBudgetBytes uint64 `json:"memory_budget_bytes,omitempty"`
	MemoryUsageBytes  uint64 `json:"memory_usage_bytes,omitempty"`

	AvailableBudgetBytes uint64 `json:"available_budget_bytes,omitempty"`

	PCIBusID string `json:"pci_bus_id,omitempty"`
}

func (d VulkanDevice) HardwareCandidate() bool {
	return d.APIVersion >= VulkanAPIVersion12 &&
		d.DeviceType == VulkanDeviceDiscrete &&
		d.ComputeQueue &&
		d.StorageBuffer16BitAccess &&
		d.DeviceLocalBytes > 0 &&
		d.UUID != ""
}
