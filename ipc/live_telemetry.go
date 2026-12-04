package ipc

import hwmon "ai-cluster/telemetry"

// All optional measurements distinguish a valid zero
// from an unsupported or unavailable sensor.
//
// These measurements are local Desktop telemetry.
// They do not replace scheduler memory budgets.
type GPUSensors struct {
	Monitor     *GPUMonitorSnapshot `json:"monitor,omitempty"`
	AdapterLUID string              `json:"adapter_luid,omitempty"`
	Additional  []hwmon.Reading     `json:"additional,omitempty"`
	PCIBusID    string              `json:"pci_bus_id,omitempty"`
	Source      string              `json:"source"`
	UUID        string              `json:"uuid,omitempty"`
	MeasuredAt  string              `json:"measured_at"`

	TemperatureC *float64 `json:"temperature_c,omitempty"`
	HotspotC     *float64 `json:"hotspot_c,omitempty"`

	UtilizationPct       *float64 `json:"utilization_pct,omitempty"`
	MemoryUtilizationPct *float64 `json:"memory_utilization_pct,omitempty"`

	MemoryUsedMB  *uint64 `json:"memory_used_mb,omitempty"`
	MemoryTotalMB *uint64 `json:"memory_total_mb,omitempty"`

	PowerW *float64 `json:"power_w,omitempty"`

	// PowerScope distinguishes the measurement's physical scope.
	// An absent scope retains the original provider semantics.
	PowerScope  string `json:"power_scope,omitempty"`
	PowerSource string `json:"power_source,omitempty"`

	CoreClockMHz   *uint64 `json:"core_clock_mhz,omitempty"`
	MemoryClockMHz *uint64 `json:"memory_clock_mhz,omitempty"`

	FanPct *float64 `json:"fan_pct,omitempty"`
	FanRPM *uint64  `json:"fan_rpm,omitempty"`
}

type NetworkInterfaceSensors struct {
	ID                     string   `json:"id"`
	Name                   string   `json:"name"`
	Physical               bool     `json:"physical"`
	ReceiveBytesPerSecond  *float64 `json:"receive_bytes_per_second,omitempty"`
	TransmitBytesPerSecond *float64 `json:"transmit_bytes_per_second,omitempty"`
	ReceiveLinkBPS         uint64   `json:"receive_link_bps,omitempty"`
	TransmitLinkBPS        uint64   `json:"transmit_link_bps,omitempty"`
}

type SystemSensors struct {
	Hardware                       *SystemHardwareSnapshot   `json:"hardware,omitempty"`
	GPUActivity                    *GPUActivitySnapshot      `json:"gpu_activity,omitempty"`
	NetworkInterfaces              []NetworkInterfaceSensors `json:"network_interfaces,omitempty"`
	PhysicalReceiveBytesPerSecond  *float64                  `json:"physical_receive_bytes_per_second,omitempty"`
	PhysicalTransmitBytesPerSecond *float64                  `json:"physical_transmit_bytes_per_second,omitempty"`

	Source     string `json:"source"`
	MeasuredAt string `json:"measured_at"`

	CPULoadPct *float64 `json:"cpu_load_pct,omitempty"`

	RAMUsedMB  *uint64 `json:"ram_used_mb,omitempty"`
	RAMTotalMB *uint64 `json:"ram_total_mb,omitempty"`

	BatteryPresent *bool    `json:"battery_present,omitempty"`
	BatteryPct     *float64 `json:"battery_pct,omitempty"`
	OnACPower      *bool    `json:"on_ac_power,omitempty"`
}
