package ipc

type FirmwareInformation struct {
	Vendor      string `json:"vendor,omitempty"`
	Version     string `json:"version,omitempty"`
	ReleaseDate string `json:"release_date,omitempty"`
}

type MotherboardInformation struct {
	Manufacturer string `json:"manufacturer,omitempty"`
	Product      string `json:"product,omitempty"`
	Revision     string `json:"revision,omitempty"`
}

type ComputerInformation struct {
	Manufacturer string `json:"manufacturer,omitempty"`
	Product      string `json:"product,omitempty"`
	Version      string `json:"version,omitempty"`
}

type ProcessorPackageInformation struct {
	Handle           uint16 `json:"smbios_handle"`
	Socket           string `json:"socket,omitempty"`
	Manufacturer     string `json:"manufacturer,omitempty"`
	Model            string `json:"model,omitempty"`
	InstalledCores   uint32 `json:"installed_cores,omitempty"`
	EnabledCores     uint32 `json:"enabled_cores,omitempty"`
	InstalledThreads uint32 `json:"installed_threads,omitempty"`
	FirmwareMaxMHz   uint32 `json:"firmware_max_mhz,omitempty"`
}

type MemoryModuleInformation struct {
	Handle         uint16  `json:"smbios_handle"`
	Locator        string  `json:"locator,omitempty"`
	Bank           string  `json:"bank,omitempty"`
	Manufacturer   string  `json:"manufacturer,omitempty"`
	PartNumber     string  `json:"part_number,omitempty"`
	MemoryType     string  `json:"memory_type,omitempty"`
	FormFactor     string  `json:"form_factor,omitempty"`
	CapacityBytes  *uint64 `json:"capacity_bytes,omitempty"`
	RatedMTps      uint32  `json:"rated_mtps,omitempty"`
	ConfiguredMTps uint32  `json:"configured_mtps,omitempty"`
}

type FirmwareInventory struct {
	Source      string `json:"source"`
	MeasuredAt  string `json:"measured_at"`
	SMBIOSMajor uint8  `json:"smbios_major"`
	SMBIOSMinor uint8  `json:"smbios_minor"`

	Firmware      *FirmwareInformation          `json:"firmware,omitempty"`
	Computer      *ComputerInformation          `json:"computer,omitempty"`
	Motherboards  []MotherboardInformation      `json:"motherboards,omitempty"`
	Processors    []ProcessorPackageInformation `json:"processors,omitempty"`
	MemoryModules []MemoryModuleInformation     `json:"memory_modules,omitempty"`

	EmptyMemoryDevices uint32 `json:"empty_memory_devices"`
}

type CPUClockInformation struct {
	Group            uint16 `json:"group"`
	LogicalProcessor uint32 `json:"logical_processor"`

	ReportedMHz *uint32 `json:"reported_mhz,omitempty"`
	MaximumMHz  *uint32 `json:"maximum_mhz,omitempty"`
	LimitMHz    *uint32 `json:"limit_mhz,omitempty"`
}

type CPULogicalLoad struct {
	Group            uint16  `json:"group"`
	LogicalProcessor uint32  `json:"logical_processor"`
	UtilizationPct   float64 `json:"utilization_pct"`
}

type CPUHardwareSnapshot struct {
	LoadSource     string           `json:"load_source,omitempty"`
	LoadMeasuredAt string           `json:"load_measured_at,omitempty"`
	LogicalLoads   []CPULogicalLoad `json:"logical_loads,omitempty"`
	Source         string           `json:"source"`
	MeasuredAt     string           `json:"measured_at"`

	ActiveCores       uint32 `json:"active_cores,omitempty"`
	ActivePackages    uint32 `json:"active_packages,omitempty"`
	LogicalProcessors uint32 `json:"logical_processors,omitempty"`
	ProcessorGroups   uint16 `json:"processor_groups,omitempty"`

	ClockSource string                `json:"clock_source,omitempty"`
	Clocks      []CPUClockInformation `json:"clocks,omitempty"`
}

type SystemHardwareSnapshot struct {
	Storage    *StorageHardwareSnapshot `json:"storage,omitempty"`
	MeasuredAt string                   `json:"measured_at"`
	Inventory  *FirmwareInventory       `json:"inventory,omitempty"`
	CPU        *CPUHardwareSnapshot     `json:"cpu,omitempty"`
}
