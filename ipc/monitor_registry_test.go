package ipc

import (
	hwmon "ai-cluster/telemetry"
	"testing"
)

func TestMonitorRegistryProjection(t *testing.T) {
	zero, temp := 0.0, 51.0

	s := GPUSensors{
		TemperatureC:   &temp,
		UtilizationPct: &zero,
		Additional: []hwmon.Reading{
			{ID: hwmon.GPUVoltage, Unit: "V", Value: 0.725},
			{ID: hwmon.GPUMemoryTemperature, Unit: "C", Value: 66},
			{ID: hwmon.GPUVoltage, Unit: "mV", Value: 725},
			{ID: hwmon.GPUTemperature, Unit: "C", Value: 90},
		},
	}

	r := s.MonitorReadings()

	if len(r) != 4 {
		t.Fatalf("unexpected readings: %+v", r)
	}

	values := make(map[string]float64)

	for _, reading := range r {
		values[reading.ID] = reading.Value
	}

	if values[hwmon.GPUTemperature] != 51 ||
		values[hwmon.GPUVoltage] != 0.725 ||
		values[hwmon.GPUMemoryTemperature] != 66 {
		t.Fatal("incorrect projection")
	}

	if v, ok := values[hwmon.GPUUtilization]; !ok || v != 0 {
		t.Fatal("genuine zero lost")
	}
}
