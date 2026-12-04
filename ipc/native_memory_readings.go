package ipc

import hwmon "ai-cluster/telemetry"

func (s GPUSensors) appendNativeMemoryReadings(
	readings []hwmon.Reading,
) []hwmon.Reading {

	if s.Source != "NVML" &&
		s.Source != "ADLX" &&
		s.Source != "ADLX + ADL (ASIC power)" {

		return readings
	}

	validPair := s.MemoryTotalMB == nil ||
		s.MemoryUsedMB == nil ||
		*s.MemoryUsedMB <= *s.MemoryTotalMB

	if validPair {

		if s.MemoryTotalMB != nil &&
			*s.MemoryTotalMB > 0 {

			readings = hwmon.Append(
				readings,
				hwmon.GPUVRAMTotal,
				float64(*s.MemoryTotalMB),
			)
		}

		if s.MemoryUsedMB != nil {

			readings = hwmon.Append(
				readings,
				hwmon.GPUVRAMUsed,
				float64(*s.MemoryUsedMB),
			)
		}

		if s.MemoryTotalMB != nil &&
			*s.MemoryTotalMB > 0 &&
			s.MemoryUsedMB != nil {

			readings = hwmon.Append(
				readings,
				hwmon.GPUVRAMOccupancy,
				100*float64(*s.MemoryUsedMB)/
					float64(*s.MemoryTotalMB),
			)
		}
	}

	// Preserve the exact provider scope.
	// This is not automatically equivalent to ASIC
	// power or to every device's total board power.
	if s.Source == "NVML" && s.PowerW != nil {

		readings = hwmon.Append(
			readings,
			hwmon.GPUNVMLReportedPower,
			*s.PowerW,
		)
	}

	return readings
}
