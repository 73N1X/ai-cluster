//go:build windows && amd64

package main

import (
	"ai-cluster/ipc"
	hwmon "ai-cluster/telemetry"
	"runtime"
	"unicode/utf16"
	"unsafe"
)

func adlxQueryExtendedInterface(object uintptr, name string) uintptr {
	if object == 0 {
		return 0
	}

	iid := append(utf16.Encode([]rune(name)), 0)

	var pin runtime.Pinner
	pin.Pin(&iid[0])
	defer pin.Unpin()

	var result uintptr

	rc := adlxObjectOutput(
		object,
		2,
		uintptr(unsafe.Pointer(&iid[0])),
		unsafe.Pointer(&result),
	)

	runtime.KeepAlive(iid)

	if !adlxOK(rc) || result == 0 {
		return 0
	}

	return result
}

func adlxCollectAdditionalMetrics(
	sample *ipc.GPUSensors,
	support uintptr,
	metrics uintptr,
) {
	if sample == nil || support == 0 || metrics == 0 {
		return
	}

	voltage := adlxReadInt(
		support, adlxExtraVoltageSupported,
		metrics, adlxExtraVoltage,
		5000,
	)

	if voltage != nil {
		sample.Additional = hwmon.Append(
			sample.Additional,
			hwmon.GPUVoltage,
			float64(*voltage)/1000.0,
		)
	}

	intake := adlxReadDouble(
		support, adlxExtraIntakeSupported,
		metrics, adlxExtraIntake,
		-40, 150,
	)

	if intake != nil {
		sample.Additional = hwmon.Append(
			sample.Additional,
			hwmon.GPUIntakeTemperature,
			*intake,
		)
	}

	support1 := adlxQueryExtendedInterface(
		support, "IADLXGPUMetricsSupport1",
	)

	if support1 == 0 {
		return
	}

	defer adlxRelease(support1)

	metrics1 := adlxQueryExtendedInterface(
		metrics, "IADLXGPUMetrics1",
	)

	if metrics1 == 0 {
		return
	}

	defer adlxRelease(metrics1)

	memory := adlxReadDouble(
		support1, adlxExtraMemoryTempSupported,
		metrics1, adlxExtraMemoryTemp,
		-40, 180,
	)

	if memory != nil {
		sample.Additional = hwmon.Append(
			sample.Additional,
			hwmon.GPUMemoryTemperature,
			*memory,
		)
	}
}
