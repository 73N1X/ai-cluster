package registry

import (
	"ai-cluster/ipc"
	hwmon "ai-cluster/telemetry"
	"ai-cluster/telemetry/adl"
	"ai-cluster/telemetry/identity"
	"math"
	"testing"
	"time"
)

func fixture(
	now time.Time,
) (identity.Binding, []ipc.GPUSensors, []adl.Snapshot) {

	timestamp := now.UTC().Format(time.RFC3339Nano)

	binding := identity.Binding{
		UUID:     "GPU-test",
		LUID:     "9d3c010000000000",
		BDF:      "03:00.0",
		VendorID: 0x1002,
		NodeMask: 1,
	}

	modern := []ipc.GPUSensors{
		{
			Source:      "ADLX",
			AdapterLUID: binding.LUID,
			MeasuredAt:  timestamp,
			Additional: []hwmon.Reading{
				{ID: hwmon.GPUTemperature, Unit: "C", Value: 51},
				{ID: hwmon.GPUUtilization, Unit: "%", Value: 0},
				{ID: hwmon.GPUVoltage, Unit: "V", Value: 0.725},
			},
		},
	}

	legacy := []adl.Snapshot{
		{
			Source:     "ADL",
			PCIBusID:   binding.BDF,
			MeasuredAt: timestamp,
			Readings: []hwmon.Reading{
				{ID: hwmon.GPUTemperature, Unit: "C", Value: 50},
				{ID: hwmon.GPUMemoryTemperature, Unit: "C", Value: 66},
				{ID: hwmon.GPUASICPower, Unit: "W", Value: 38},
				{ID: hwmon.GPUVoltage, Unit: "V", Value: 0.750},
			},
		},
	}

	return binding, modern, legacy
}

func findSensor(
	result DeviceSnapshot,
	id string,
) (Sensor, bool) {

	for _, sensor := range result.Sensors {
		if sensor.ID == id {
			return sensor, true
		}
	}

	return Sensor{}, false
}

func TestUnifiedAMDReadings(t *testing.T) {

	now := time.Now()
	binding, modern, legacy := fixture(now)

	result, err := MergeAMD(
		binding, modern, legacy, now,
	)

	if err != nil {
		t.Fatal(err)
	}

	if len(result.Sensors) != 5 ||
		len(result.Sources) != 2 {

		t.Fatalf("unexpected registry: %+v", result)
	}

	temperature, ok := findSensor(
		result, hwmon.GPUTemperature,
	)

	if !ok ||
		temperature.Selected.Source != "ADLX" ||
		temperature.Selected.Value != 51 ||
		len(temperature.Candidates) != 2 {

		t.Fatal("temperature reconciliation failed")
	}

	memory, ok := findSensor(
		result, hwmon.GPUMemoryTemperature,
	)

	if !ok ||
		memory.Selected.Source != "ADL" ||
		memory.Selected.Value != 66 {

		t.Fatal("complementary sensor missing")
	}

	utilization, ok := findSensor(
		result, hwmon.GPUUtilization,
	)

	if !ok || utilization.Selected.Value != 0 {
		t.Fatal("valid zero utilization lost")
	}

	if _, ok := findSensor(
		result, hwmon.GPUBoardPower,
	); ok {
		t.Fatal("ASIC power confused with board power")
	}
}

func TestStaleProviderFallback(t *testing.T) {

	now := time.Now()
	binding, modern, legacy := fixture(now)

	modern[0].MeasuredAt = now.Add(
		-11 * time.Second,
	).Format(time.RFC3339Nano)

	result, err := MergeAMD(
		binding, modern, legacy, now,
	)

	if err != nil {
		t.Fatal(err)
	}

	temperature, ok := findSensor(
		result, hwmon.GPUTemperature,
	)

	if !ok || temperature.Selected.Source != "ADL" ||
		len(temperature.Candidates) != 1 ||
		len(result.Sources) != 1 {

		t.Fatal("stale provider fallback failed")
	}
}

func TestMissingProviderFallback(t *testing.T) {

	now := time.Now()
	binding, modern, legacy := fixture(now)

	for _, test := range []struct {
		modern   []ipc.GPUSensors
		legacy   []adl.Snapshot
		expected string
	}{
		{modern, nil, "ADLX"},
		{nil, legacy, "ADL"},
	} {

		result, err := MergeAMD(
			binding, test.modern, test.legacy, now,
		)

		if err != nil || len(result.Sources) != 1 ||
			result.Sources[0] != test.expected {

			t.Fatalf("fallback failed: %v %+v", err, result)
		}
	}
}

func TestRejectIdentityConflicts(t *testing.T) {

	for _, name := range []string{
		"wrong_pci",
		"wrong_uuid",
		"wrong_luid_same_pci",
		"duplicate_adlx",
		"duplicate_adl",
		"duplicate_sensor",
		"wrong_vendor",
		"linked_adapter",
		"future_samples",
	} {

		t.Run(name, func(t *testing.T) {

			now := time.Now()
			binding, modern, legacy := fixture(now)

			switch name {

			case "wrong_pci":
				modern[0].PCIBusID = "04:00.0"

			case "wrong_uuid":
				modern[0].UUID = "GPU-other"

			case "wrong_luid_same_pci":
				modern[0].AdapterLUID = "aa01000000000000"
				modern[0].PCIBusID = binding.BDF

			case "duplicate_adlx":
				modern = append(modern, modern[0])

			case "duplicate_adl":
				legacy = append(legacy, legacy[0])

			case "duplicate_sensor":
				legacy[0].Readings = append(
					legacy[0].Readings,
					legacy[0].Readings[0],
				)

			case "wrong_vendor":
				binding.VendorID = 0x10de

			case "linked_adapter":
				binding.NodeMask = 3

			case "future_samples":
				future := now.Add(time.Second).Format(
					time.RFC3339Nano,
				)
				modern[0].MeasuredAt = future
				legacy[0].MeasuredAt = future
			}

			if _, err := MergeAMD(
				binding, modern, legacy, now,
			); err == nil {

				t.Fatal("invalid registry input accepted")
			}
		})
	}
}

func TestInvalidSensorValues(t *testing.T) {

	now := time.Now()
	binding, modern, legacy := fixture(now)

	legacy[0].Readings = append(
		legacy[0].Readings,
		hwmon.Reading{
			ID:    hwmon.GPUHotspot,
			Unit:  "C",
			Value: math.NaN(),
		},
		hwmon.Reading{
			ID:    hwmon.GPUFanRPM,
			Unit:  "%",
			Value: 99,
		},
		hwmon.Reading{
			ID:    hwmon.GPUFanPercent,
			Unit:  "%",
			Value: 150,
		},
	)

	result, err := MergeAMD(
		binding, modern, legacy, now,
	)

	if err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{
		hwmon.GPUHotspot,
		hwmon.GPUFanRPM,
		hwmon.GPUFanPercent,
	} {

		if _, ok := findSensor(result, id); ok {
			t.Fatalf("invalid reading accepted: %s", id)
		}
	}
}
