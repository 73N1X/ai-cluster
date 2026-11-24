//go:build windows && amd64

package main

import (
	"ai-cluster/protocol"
	"fmt"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	cudaComputeMajor = 75
	cudaComputeMinor = 76
)

//go:uintptrescapes
func cudaCall(
	proc *windows.LazyProc,
	args ...uintptr,
) error {
	result, _, _ := proc.Call(args...)

	if result != 0 {
		return fmt.Errorf(
			"%s returned CUDA error %d",
			proc.Name, result,
		)
	}

	return nil
}

func probeCUDA() protocol.ComputeTelemetry {
	result := protocol.ComputeTelemetry{
		MeasuredAt: time.Now().UTC(),
	}

	fail := func(err error) protocol.ComputeTelemetry {
		result.Error = err.Error()
		result.CUDAInitialized = false
		result.CUDADevices = nil
		return result
	}

	dll := windows.NewLazySystemDLL("nvcuda.dll")

	if err := dll.Load(); err != nil {
		return fail(fmt.Errorf(
			"CUDA driver unavailable: %w", err,
		))
	}

	init := dll.NewProc("cuInit")
	version := dll.NewProc("cuDriverGetVersion")
	count := dll.NewProc("cuDeviceGetCount")
	get := dll.NewProc("cuDeviceGet")
	name := dll.NewProc("cuDeviceGetName")
	uuid := dll.NewProc("cuDeviceGetUuid")
	attr := dll.NewProc("cuDeviceGetAttribute")
	memory := dll.NewProc("cuDeviceTotalMem_v2")

	procedures := []*windows.LazyProc{
		init, version, count, get,
		name, uuid, attr, memory,
	}

	for _, proc := range procedures {
		if err := proc.Find(); err != nil {
			return fail(err)
		}
	}

	if err := cudaCall(init, 0); err != nil {
		return fail(err)
	}

	var driverVersion int32

	if err := cudaCall(
		version,
		uintptr(unsafe.Pointer(&driverVersion)),
	); err != nil {
		return fail(err)
	}

	result.CUDADriverAPI = int(driverVersion)

	var deviceCount int32

	if err := cudaCall(
		count,
		uintptr(unsafe.Pointer(&deviceCount)),
	); err != nil {
		return fail(err)
	}

	if deviceCount < 1 || deviceCount > 32 {
		return fail(fmt.Errorf(
			"invalid CUDA device count: %d",
			deviceCount,
		))
	}

	for i := int32(0); i < deviceCount; i++ {
		var device int32
		var major, minor int32
		var total uint64
		var deviceName [256]byte
		var deviceUUID [16]byte

		if err := cudaCall(
			get,
			uintptr(unsafe.Pointer(&device)),
			uintptr(i),
		); err != nil {
			return fail(err)
		}

		if err := cudaCall(
			name,
			uintptr(unsafe.Pointer(&deviceName[0])),
			uintptr(len(deviceName)),
			uintptr(device),
		); err != nil {
			return fail(err)
		}

		if err := cudaCall(
			uuid,
			uintptr(unsafe.Pointer(&deviceUUID[0])),
			uintptr(device),
		); err != nil {
			return fail(err)
		}

		if err := cudaCall(
			attr,
			uintptr(unsafe.Pointer(&major)),
			cudaComputeMajor,
			uintptr(device),
		); err != nil {
			return fail(err)
		}

		if err := cudaCall(
			attr,
			uintptr(unsafe.Pointer(&minor)),
			cudaComputeMinor,
			uintptr(device),
		); err != nil {
			return fail(err)
		}

		if err := cudaCall(
			memory,
			uintptr(unsafe.Pointer(&total)),
			uintptr(device),
		); err != nil {
			return fail(err)
		}

		id := fmt.Sprintf(
			"GPU-%x-%x-%x-%x-%x",
			deviceUUID[0:4],
			deviceUUID[4:6],
			deviceUUID[6:8],
			deviceUUID[8:10],
			deviceUUID[10:16],
		)

		detected := protocol.CUDADevice{
			Index: int(i),
			UUID:  id,

			Name: strings.TrimRight(
				string(deviceName[:]), "\x00",
			),

			ComputeMajor: int(major),
			ComputeMinor: int(minor),
			MemoryBytes:  total,
		}

		populateCUDAPhysicalIdentity(
			dll,
			uintptr(device),
			&detected,
		)

		result.CUDADevices = append(
			result.CUDADevices,
			detected,
		)

	}

	result.CUDAInitialized = true

	return result
}
