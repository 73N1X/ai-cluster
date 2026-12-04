package telemetry

import "math"

type Reading struct {
	ID    string  `json:"id"`
	Unit  string  `json:"unit"`
	Value float64 `json:"value"`
}

type Definition struct {
	Unit string
	Min  float64
	Max  float64
}

const (
	GPUTemperature       = "gpu.temperature.edge"
	GPUHotspot           = "gpu.temperature.hotspot"
	GPUMemoryTemperature = "gpu.temperature.memory"
	GPUIntakeTemperature = "gpu.temperature.intake"
	GPUVoltage           = "gpu.voltage.core"
	GPUBoardPower        = "gpu.power.board"
	GPUUtilization       = "gpu.utilization.core"
	GPUMemoryUtilization = "gpu.utilization.memory"
	GPUCoreClock         = "gpu.clock.core"
	GPUMemoryClock       = "gpu.clock.memory"
	GPUFanRPM            = "gpu.fan.rpm"
	GPUFanPercent        = "gpu.fan.percent"
	CPULoad              = "cpu.utilization.total"
	CPUTemperature       = "cpu.temperature.package"
	CPUPower             = "cpu.power.package"
	CPUClock             = "cpu.clock.core"
	BatteryPercent       = "system.battery.percent"
)

const (
	GPUSoCClock            = "gpu.clock.soc"
	GPUDecoderClock1       = "gpu.clock.decoder.1"
	GPUDecoderClock2       = "gpu.clock.decoder.2"
	GPUSoCVoltage          = "gpu.voltage.soc"
	GPUMemoryVoltage       = "gpu.voltage.memory"
	GPUASICPower           = "gpu.power.asic"
	GPUMemoryActivity      = "gpu.activity.memory_controller"
	GPUVRMVDDCTemperature  = "gpu.temperature.vrm.vddc"
	GPUVRMMVDD0Temperature = "gpu.temperature.vrm.mvdd0"
	GPUVRMMVDD1Temperature = "gpu.temperature.vrm.mvdd1"
	GPUPCIeLanes           = "gpu.pcie.lanes"
)

var definitions = map[string]Definition{

	GPUChipMaxTemperature: {Unit: "C", Min: -40, Max: 180},
	GPUChipSupplyVoltage:  {Unit: "V", Min: 0, Max: 5},
	GPUMemoryPower:        {Unit: "W", Min: 0, Max: 1000},
	GPUGlobalActivity:     {Unit: "%", Min: 0, Max: 100},
	GPURenderActivity:     {Unit: "%", Min: 0, Max: 100},
	GPUMediaActivity:      {Unit: "%", Min: 0, Max: 100},
	GPUMaxFanRPM:          {Unit: "RPM", Min: 0, Max: 100000},
	GPUVRAMUsed:           {Unit: "MiB", Min: 0, Max: 16777216},
	GPUVRAMTotal:          {Unit: "MiB", Min: 1, Max: 16777216},
	GPUVRAMOccupancy:      {Unit: "%", Min: 0, Max: 100},
	GPUNVMLReportedPower:  {Unit: "W", Min: 0, Max: 2000},

	GPUFramebufferActivity: {Unit: "%", Min: 0, Max: 100},
	GPUVideoActivity:       {Unit: "%", Min: 0, Max: 100},
	GPUBusActivity:         {Unit: "%", Min: 0, Max: 100},
	GPUVideoClock:          {Unit: "MHz", Min: 0, Max: 100000},
	GPUProcessorClock:      {Unit: "MHz", Min: 0, Max: 100000},
	GPUBoardTemperature:    {Unit: "C", Min: -40, Max: 150},
	GPUPowerTemperature:    {Unit: "C", Min: -40, Max: 180},
	GPUPerformanceState:    {Unit: "state", Min: 0, Max: 15},

	GPUSoCClock:            {"MHz", 0, 100000},
	GPUDecoderClock1:       {"MHz", 0, 100000},
	GPUDecoderClock2:       {"MHz", 0, 100000},
	GPUSoCVoltage:          {"V", 0, 5},
	GPUMemoryVoltage:       {"V", 0, 5},
	GPUASICPower:           {"W", 0, 2000},
	GPUMemoryActivity:      {"%", 0, 100},
	GPUVRMVDDCTemperature:  {"C", -40, 180},
	GPUVRMMVDD0Temperature: {"C", -40, 180},
	GPUVRMMVDD1Temperature: {"C", -40, 180},
	GPUPCIeLanes:           {"lanes", 1, 32},
	GPUTemperature:         {"C", -40, 150},
	GPUHotspot:             {"C", -40, 180},
	GPUMemoryTemperature:   {"C", -40, 180},
	GPUIntakeTemperature:   {"C", -40, 150},
	GPUVoltage:             {"V", 0, 5},
	GPUBoardPower:          {"W", 0, 2000},
	GPUUtilization:         {"%", 0, 100},
	GPUMemoryUtilization:   {"%", 0, 100},
	GPUCoreClock:           {"MHz", 0, 100000},
	GPUMemoryClock:         {"MHz", 0, 100000},
	GPUFanRPM:              {"RPM", 0, 100000},
	GPUFanPercent:          {"%", 0, 100},
	CPULoad:                {"%", 0, 100},
	CPUTemperature:         {"C", -40, 150},
	CPUPower:               {"W", 0, 2000},
	CPUClock:               {"MHz", 0, 100000},
	BatteryPercent:         {"%", 0, 100},
}

func Lookup(id string) (Definition, bool) {
	d, ok := definitions[id]
	return d, ok
}

func NewReading(id string, value float64) (Reading, bool) {
	d, ok := Lookup(id)

	if !ok || math.IsNaN(value) || math.IsInf(value, 0) ||
		value < d.Min || value > d.Max {
		return Reading{}, false
	}

	return Reading{ID: id, Unit: d.Unit, Value: value}, true
}

func Append(readings []Reading, id string, value float64) []Reading {
	r, ok := NewReading(id, value)

	if !ok {
		return readings
	}

	for _, previous := range readings {
		if previous.ID == id {
			return readings
		}
	}

	return append(readings, r)
}
