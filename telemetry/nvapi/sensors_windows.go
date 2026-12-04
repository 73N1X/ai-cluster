//go:build windows && amd64

package nvapi

import (
	"ai-cluster/ipc"
	hwmon "ai-cluster/telemetry"

	"runtime"
	"syscall"
	"time"
	"unsafe"
)

func (p *Provider) sampleGPU(
	handle uintptr,
	luid string,
) ipc.GPUSensors {

	sample := ipc.GPUSensors{
		Source:      "NVAPI",
		AdapterLUID: luid,
		MeasuredAt: time.Now().UTC().Format(
			time.RFC3339Nano,
		),
	}

	add := func(id string, value float64) {

		sample.Additional = hwmon.Append(
			sample.Additional,
			id,
			value,
		)
	}

	utilization := utilizationData{
		Version: version(
			unsafe.Sizeof(utilizationData{}), 1,
		),
	}

	if outputCall(
		p.utilization,
		handle,
		unsafe.Pointer(&utilization),
	) {

		ids := []string{
			hwmon.GPUUtilization,
			hwmon.GPUFramebufferActivity,
			hwmon.GPUVideoActivity,
			hwmon.GPUBusActivity,
		}

		for index, id := range ids {

			domain := utilization.Domains[index]

			if domain.Flags&1 != 0 {

				add(
					id,
					float64(domain.Value),
				)
			}
		}
	}

	clocks := clockData{
		Version: version(
			unsafe.Sizeof(clockData{}), 3,
		),
	}

	if outputCall(
		p.clocks,
		handle,
		unsafe.Pointer(&clocks),
	) {

		domains := []struct {
			Index int
			ID    string
		}{
			{0, hwmon.GPUCoreClock},
			{4, hwmon.GPUMemoryClock},
			{7, hwmon.GPUProcessorClock},
			{8, hwmon.GPUVideoClock},
		}

		for _, entry := range domains {

			domain := clocks.Domains[entry.Index]

			if domain.Flags&1 != 0 {

				add(
					entry.ID,
					float64(domain.Value)/1000,
				)
			}
		}
	}

	if p.thermal != 0 {

		thermal := thermalData{
			Version: version(
				unsafe.Sizeof(thermalData{}), 2,
			),
		}

		var pin runtime.Pinner

		pin.Pin(&thermal)

		rc, _, _ := syscall.SyscallN(
			p.thermal,
			handle,
			15,
			uintptr(unsafe.Pointer(&thermal)),
		)

		pin.Unpin()

		runtime.KeepAlive(&thermal)

		if statusOK(rc) && thermal.Count <= 3 {

			targets := []struct {
				Target int32
				ID     string
			}{
				{1, hwmon.GPUTemperature},
				{2, hwmon.GPUMemoryTemperature},
				{4, hwmon.GPUPowerTemperature},
				{8, hwmon.GPUBoardTemperature},
			}

			for _, target := range targets {

				found := false
				var highest float64

				for _, sensor := range thermal.Sensors[:thermal.Count] {

					if sensor.Target != target.Target {
						continue
					}

					value := float64(sensor.Current)

					if _, ok := hwmon.NewReading(
						target.ID,
						value,
					); !ok {

						continue
					}

					if !found || value > highest {

						highest = value
						found = true
					}
				}

				if found {

					add(
						target.ID,
						highest,
					)
				}
			}
		}
	}

	if value, ok := scalar(p.tach, handle); ok {

		add(
			hwmon.GPUFanRPM,
			float64(value),
		)
	}

	if value, ok := scalar(p.pstate, handle); ok {

		add(
			hwmon.GPUPerformanceState,
			float64(value),
		)
	}

	if value, ok := scalar(p.width, handle); ok {

		add(
			hwmon.GPUPCIeLanes,
			float64(value),
		)
	}

	return sample
}
