package ipc

import hwmon "ai-cluster/telemetry"

func appendMonitorReading[T ~uint64 | ~float64](
	result []hwmon.Reading,
	id string,
	value *T,
) []hwmon.Reading {
	if value == nil {
		return result
	}

	return hwmon.Append(result, id, float64(*value))
}

func (s GPUSensors) MonitorReadings() []hwmon.Reading {
	var r []hwmon.Reading

	r = appendMonitorReading(r, hwmon.GPUTemperature, s.TemperatureC)
	r = appendMonitorReading(r, hwmon.GPUHotspot, s.HotspotC)
	if s.PowerScope == "asic" {
		r = appendMonitorReading(
			r, "gpu.power.asic", s.PowerW,
		)
	} else {
		r = appendMonitorReading(
			r, hwmon.GPUBoardPower, s.PowerW,
		)
	}
	r = appendMonitorReading(r, hwmon.GPUUtilization, s.UtilizationPct)
	r = appendMonitorReading(r, hwmon.GPUMemoryUtilization, s.MemoryUtilizationPct)
	r = appendMonitorReading(r, hwmon.GPUCoreClock, s.CoreClockMHz)
	r = appendMonitorReading(r, hwmon.GPUMemoryClock, s.MemoryClockMHz)
	r = appendMonitorReading(r, hwmon.GPUFanRPM, s.FanRPM)
	r = appendMonitorReading(r, hwmon.GPUFanPercent, s.FanPct)

	for _, reading := range s.Additional {
		d, ok := hwmon.Lookup(reading.ID)

		if ok && d.Unit == reading.Unit {
			r = hwmon.Append(r, reading.ID, reading.Value)
		}
	}

	return s.appendNativeMemoryReadings(r)
}

func (s SystemSensors) MonitorReadings() []hwmon.Reading {
	var r []hwmon.Reading

	r = appendMonitorReading(r, hwmon.CPULoad, s.CPULoadPct)
	r = appendMonitorReading(r, hwmon.BatteryPercent, s.BatteryPct)

	return r
}
