package main

import (
	"ai-cluster/ipc"
	"testing"
	"time"
)

func amdPowerFixture(now time.Time) ipc.GPUSensors {

	stamp := now.Format(time.RFC3339Nano)

	used := uint64(2883)

	return ipc.GPUSensors{
		Source:       "ADLX",
		MeasuredAt:   stamp,
		MemoryUsedMB: &used,

		Monitor: &ipc.GPUMonitorSnapshot{
			MeasuredAt: stamp,

			Sensors: []ipc.MonitorSensor{
				{
					ID: "gpu.power.asic",

					Selected: ipc.MonitorObservation{
						ID:         "gpu.power.asic",
						Source:     "ADL",
						Unit:       "W",
						Value:      39,
						MeasuredAt: stamp,
					},
				},
			},
		},
	}
}

func TestAMDReportedPowerProjection(t *testing.T) {

	now := time.Now().UTC()

	raw := amdPowerFixture(now)
	view := raw

	projectAMDReportedPower(&view, now)

	if view.PowerW == nil ||
		*view.PowerW != 39 ||
		view.PowerScope != "asic" ||
		view.PowerSource != "ADL" {

		t.Fatalf("Missing ASIC power: %+v", view)
	}

	if raw.PowerW != nil || raw.Source != "ADLX" {
		t.Fatal("Raw provider data modified")
	}

	var asic, memory bool

	for _, reading := range view.MonitorReadings() {

		switch reading.ID {

		case "gpu.power.asic":
			asic = reading.Value == 39

		case "gpu.power.board":
			t.Fatal("ASIC power mislabeled as board power")

		case "gpu.memory.used":
			memory = reading.Value == 2883
		}
	}

	if !asic || !memory {
		t.Fatal("Power or native memory reading lost")
	}
}

func TestAMDReportedPowerPreservesPrimary(t *testing.T) {

	now := time.Now().UTC()

	view := amdPowerFixture(now)

	watts := float64(100)
	view.PowerW = &watts

	projectAMDReportedPower(&view, now)

	if *view.PowerW != 100 ||
		view.PowerScope != "" ||
		view.Source != "ADLX" {

		t.Fatal("Primary provider power was overwritten")
	}
}

func TestAMDReportedPowerRejectsInvalidSamples(t *testing.T) {

	now := time.Now().UTC()

	cases := []struct {
		name   string
		change func(*ipc.GPUSensors)
	}{
		{
			"stale",
			func(v *ipc.GPUSensors) {
				v.Monitor.Sensors[0].Selected.MeasuredAt =
					now.Add(-time.Minute).Format(time.RFC3339Nano)
			},
		},
		{
			"wrong source",
			func(v *ipc.GPUSensors) {
				v.Monitor.Sensors[0].Selected.Source = "Unknown"
			},
		},
		{
			"wrong unit",
			func(v *ipc.GPUSensors) {
				v.Monitor.Sensors[0].Selected.Unit = "V"
			},
		},
		{
			"negative power",
			func(v *ipc.GPUSensors) {
				v.Monitor.Sensors[0].Selected.Value = -1
			},
		},
		{
			"duplicate sensor",
			func(v *ipc.GPUSensors) {
				v.Monitor.Sensors = append(
					v.Monitor.Sensors,
					v.Monitor.Sensors[0],
				)
			},
		},
	}

	for _, tc := range cases {

		t.Run(tc.name, func(t *testing.T) {

			view := amdPowerFixture(now)
			tc.change(&view)

			projectAMDReportedPower(&view, now)

			if view.PowerW != nil ||
				view.PowerScope != "" {

				t.Fatal("Invalid sample accepted")
			}
		})
	}
}
