package registry

import (
	"ai-cluster/ipc"
	hwmon "ai-cluster/telemetry"
	"ai-cluster/telemetry/identity"

	"testing"
	"time"
)

func TestMergeNVIDIA(t *testing.T) {

	now := time.Now().UTC()

	timestamp := now.Format(
		time.RFC3339Nano,
	)

	binding := identity.Binding{
		UUID:     "GPU-test-nvidia",
		LUID:     "0102030405060708",
		VendorID: 0x10de,
		NodeMask: 1,
	}

	temp := 50.0

	nvml := ipc.GPUSensors{
		Source:       "NVML",
		UUID:         binding.UUID,
		MeasuredAt:   timestamp,
		TemperatureC: &temp,
	}

	nvapi := ipc.GPUSensors{
		Source:      "NVAPI",
		AdapterLUID: binding.LUID,
		MeasuredAt:  timestamp,
	}

	nvapi.Additional = hwmon.Append(
		nvapi.Additional,
		hwmon.GPUTemperature,
		51,
	)

	nvapi.Additional = hwmon.Append(
		nvapi.Additional,
		hwmon.GPUFanRPM,
		1200,
	)

	snapshot, err := MergeNVIDIA(
		binding,
		&nvml,
		&nvapi,
		now,
	)

	if err != nil {
		t.Fatal(err)
	}

	if len(snapshot.Sensors) != 2 ||
		len(snapshot.Sources) != 2 {

		t.Fatalf("unexpected snapshot: %+v", snapshot)
	}

	for _, sensor := range snapshot.Sensors {

		if sensor.ID == hwmon.GPUTemperature {

			if sensor.Selected.Source != "NVML" ||
				sensor.Selected.Value != 50 ||
				len(sensor.Candidates) != 2 {

				t.Fatal("incorrect provider selection")
			}
		}
	}

	fallback, err := MergeNVIDIA(
		binding,
		nil,
		&nvapi,
		now,
	)

	if err != nil ||
		len(fallback.Sensors) != 2 {

		t.Fatal("NVAPI fallback failed", err)
	}

	fallback, err = MergeNVIDIA(
		binding,
		&nvml,
		nil,
		now,
	)

	if err != nil ||
		len(fallback.Sensors) != 1 {

		t.Fatal("NVML fallback failed", err)
	}

	stale := nvapi

	stale.MeasuredAt = now.Add(
		-MaxSampleAge - time.Second,
	).Format(time.RFC3339Nano)

	fallback, err = MergeNVIDIA(
		binding,
		&nvml,
		&stale,
		now,
	)

	if err != nil ||
		len(fallback.Sources) != 1 {

		t.Fatal("stale NVAPI sample accepted", err)
	}

	wrong := nvapi
	wrong.AdapterLUID = "0807060504030201"

	if _, err := MergeNVIDIA(
		binding,
		&nvml,
		&wrong,
		now,
	); err == nil {

		t.Fatal("conflicting LUID accepted")
	}

	wrongNVML := nvml
	wrongNVML.UUID = "GPU-other"

	if _, err := MergeNVIDIA(
		binding,
		&wrongNVML,
		&nvapi,
		now,
	); err == nil {

		t.Fatal("conflicting UUID accepted")
	}
}
