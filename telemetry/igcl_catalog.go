package telemetry

const (
	GPUChipMaxTemperature = "gpu.temperature.chip_max"
	GPUChipSupplyVoltage  = "gpu.voltage.gpu_supply"
	GPUMemoryPower        = "gpu.power.memory"
	GPUGlobalActivity     = "gpu.activity.global"
	GPURenderActivity     = "gpu.activity.render_compute"
	GPUMediaActivity      = "gpu.activity.media"
	GPUMaxFanRPM          = "gpu.fan.rpm.max"

	GPUVRAMUsed          = "gpu.memory.used"
	GPUVRAMTotal         = "gpu.memory.total"
	GPUVRAMOccupancy     = "gpu.memory.occupancy"
	GPUNVMLReportedPower = "gpu.power.nvml_reported"
)
