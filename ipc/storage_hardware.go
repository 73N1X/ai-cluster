package ipc

type StorageTemperature struct {
	Sensor       uint8   `json:"sensor"`
	TemperatureC float64 `json:"temperature_c"`
}

type NVMeHealthInformation struct {
	CriticalWarning uint8 `json:"critical_warning"`

	TemperatureC *float64 `json:"temperature_c,omitempty"`

	Temperatures []StorageTemperature `json:"temperatures,omitempty"`

	AvailableSparePct *uint8 `json:"available_spare_pct,omitempty"`

	AvailableSpareThresholdPct *uint8 `json:"available_spare_threshold_pct,omitempty"`

	PercentageUsed uint8 `json:"percentage_used"`

	DataUnitsRead    string `json:"data_units_read,omitempty"`
	DataUnitsWritten string `json:"data_units_written,omitempty"`

	EstimatedBytesRead    string `json:"estimated_bytes_read,omitempty"`
	EstimatedBytesWritten string `json:"estimated_bytes_written,omitempty"`

	HostReadCommands  string `json:"host_read_commands"`
	HostWriteCommands string `json:"host_write_commands"`

	ControllerBusyMinutes string `json:"controller_busy_minutes"`

	PowerCycles     string `json:"power_cycles"`
	PowerOnHours    string `json:"power_on_hours"`
	UnsafeShutdowns string `json:"unsafe_shutdowns"`

	MediaErrors     string `json:"media_errors"`
	ErrorLogEntries string `json:"error_log_entries"`
}

type StorageDeviceInformation struct {
	DeviceNumber uint32 `json:"device_number"`
	DeviceName   string `json:"device_name"`
	Model        string `json:"model,omitempty"`
	Firmware     string `json:"firmware,omitempty"`

	BusType string `json:"bus_type"`

	Source     string `json:"source"`
	MeasuredAt string `json:"measured_at"`

	NVMe *NVMeHealthInformation `json:"nvme,omitempty"`
}

type StorageHardwareSnapshot struct {
	Source     string `json:"source"`
	MeasuredAt string `json:"measured_at"`

	EnumeratedDevices   uint32 `json:"enumerated_devices"`
	UnclassifiedDevices uint32 `json:"unclassified_devices"`

	NVMeDevices       uint32 `json:"nvme_devices"`
	NVMeQueryFailures uint32 `json:"nvme_query_failures"`

	Devices []StorageDeviceInformation `json:"devices"`
}
