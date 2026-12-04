package adl

import (
	hwmon "ai-cluster/telemetry"
	"testing"
	"time"
)

func TestSevenLogicalAdapters(t *testing.T) {

	var adapters []Adapter

	for i := int32(0); i < 7; i++ {
		adapters = append(adapters, Adapter{
			Index:   i,
			Vendor:  1002,
			Bus:     3,
			Exists:  true,
			Present: true,
		})
	}

	groups := GroupAdapters(adapters)

	if len(groups) != 1 {
		t.Fatalf("expected one PCI group: %+v", groups)
	}

	if len(groups[0].Indices) != 7 ||
		groups[0].PCIBusID != "03:00.0" {
		t.Fatalf("incorrect group: %+v", groups[0])
	}
}

func TestSeparatePCIAddresses(t *testing.T) {

	groups := GroupAdapters([]Adapter{
		{Index: 0, Vendor: 1002, Bus: 3, Exists: true},
		{Index: 1, Vendor: 1002, Bus: 4, Exists: true},
		{Index: 2, Vendor: 1002, Bus: -1, Exists: true},
	})

	if len(groups) != 2 {
		t.Fatalf("incorrect grouping: %+v", groups)
	}
}

func TestRX5700XTNormalization(t *testing.T) {

	raw := make([]SensorPair, 256)

	raw[8] = SensorPair{1, 50}
	raw[9] = SensorPair{1, 66}
	raw[10] = SensorPair{1, 0}
	raw[14] = SensorPair{1, 945}
	raw[15] = SensorPair{1, 27}
	raw[16] = SensorPair{1, 787}
	raw[19] = SensorPair{1, 0}
	raw[20] = SensorPair{1, 1}
	raw[21] = SensorPair{1, 725}
	raw[22] = SensorPair{1, 850}
	raw[23] = SensorPair{1, 38}
	raw[25] = SensorPair{1, 0}
	raw[26] = SensorPair{1, 0}
	raw[27] = SensorPair{1, 52}
	raw[40] = SensorPair{1, 3}
	raw[41] = SensorPair{1, 16}

	result := Normalize(
		AdapterGroup{PCIBusID: "03:00.0", Indices: []int32{0}},
		0, raw, time.Now(),
	)

	values := make(map[string]float64)

	for _, r := range result.Readings {
		values[r.ID] = r.Value
	}

	if values[hwmon.GPUMemoryTemperature] != 66 {
		t.Fatal("memory temperature mismatch")
	}

	if values[hwmon.GPUVoltage] != 0.725 ||
		values[hwmon.GPUSoCVoltage] != 0.787 ||
		values[hwmon.GPUMemoryVoltage] != 0.850 {
		t.Fatal("voltage normalization mismatch")
	}

	if values[hwmon.GPUASICPower] != 38 {
		t.Fatal("ASIC power mismatch")
	}

	if _, ok := values[hwmon.GPUBoardPower]; ok {
		t.Fatal("ASIC power incorrectly mapped to board power")
	}

	if v, ok := values[hwmon.GPUUtilization]; !ok || v != 0 {
		t.Fatal("valid zero utilization lost")
	}

	if _, ok := values[hwmon.GPUVRMVDDCTemperature]; ok {
		t.Fatal("suspect VRM temperature published")
	}

	suspect := 0

	for _, r := range result.Raw {
		if r.Status == "suspect_zero_temperature" {
			suspect++
		}
	}

	if suspect != 3 {
		t.Fatalf("expected three suspect sensors, got %d", suspect)
	}
}
