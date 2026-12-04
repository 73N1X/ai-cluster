//go:build windows && amd64

package systemhw

import (
	"ai-cluster/ipc"

	"encoding/binary"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var kernel = windows.NewLazySystemDLL("kernel32.dll")
var power = windows.NewLazySystemDLL("powrprof.dll")

var getFirmware = kernel.NewProc("GetSystemFirmwareTable")
var getTopology = kernel.NewProc("GetLogicalProcessorInformationEx")
var getProcessorCount = kernel.NewProc("GetActiveProcessorCount")
var getGroupCount = kernel.NewProc("GetActiveProcessorGroupCount")
var getProcessorPower = power.NewProc("CallNtPowerInformation")

const (
	rsmbProvider         = 0x52534d42
	relationCore         = 0
	relationPackage      = 3
	allProcessorGroups   = 0xffff
	processorInformation = 11
)

type processorPowerInformation struct {
	Number           uint32
	MaxMHz           uint32
	CurrentMHz       uint32
	MHzLimit         uint32
	MaxIdleState     uint32
	CurrentIdleState uint32
}

var (
	_ [24 - int(unsafe.Sizeof(processorPowerInformation{}))]byte
	_ [int(unsafe.Sizeof(processorPowerInformation{})) - 24]byte
)

func ReadFirmwareInventory() (*ipc.FirmwareInventory, error) {

	if err := getFirmware.Find(); err != nil {

		return nil, err
	}

	size, _, _ := getFirmware.Call(
		rsmbProvider, 0, 0, 0,
	)

	if size < 8 || size > MaxFirmwareBytes {

		return nil, fmt.Errorf(
			"invalid firmware response size",
		)
	}

	raw := make([]byte, int(size))

	var pin runtime.Pinner
	pin.Pin(&raw[0])
	defer pin.Unpin()

	written, _, _ := getFirmware.Call(
		rsmbProvider,
		0,
		uintptr(unsafe.Pointer(&raw[0])),
		size,
	)

	runtime.KeepAlive(raw)

	if written != size {

		return nil, fmt.Errorf(
			"firmware table size changed",
		)
	}

	inventory, err := ParseRawSMBIOS(
		raw,
		time.Now().UTC(),
	)

	if err != nil {

		return nil, err
	}

	return &inventory, nil
}

func countTopologyRecords(
	relationship uint32,
) (uint32, error) {

	if err := getTopology.Find(); err != nil {

		return 0, err
	}

	var length uint32
	var pin runtime.Pinner

	pin.Pin(&length)
	defer pin.Unpin()

	ok, _, _ := getTopology.Call(
		uintptr(relationship),
		0,
		uintptr(unsafe.Pointer(&length)),
	)

	if ok != 0 ||
		length < 8 ||
		length > 4*1024*1024 {

		return 0, fmt.Errorf(
			"invalid topology buffer size",
		)
	}

	// Keep the native structure buffer 8-byte aligned.
	words := make(
		[]uint64,
		(int(length)+7)/8,
	)

	pin.Pin(&words[0])

	capacity := length

	ok, _, _ = getTopology.Call(
		uintptr(relationship),
		uintptr(unsafe.Pointer(&words[0])),
		uintptr(unsafe.Pointer(&length)),
	)

	if ok == 0 ||
		length == 0 ||
		length > capacity {

		return 0, fmt.Errorf(
			"processor topology query failed",
		)
	}

	raw := unsafe.Slice(
		(*byte)(unsafe.Pointer(&words[0])),
		int(length),
	)

	var count uint32

	for len(raw) > 0 {

		if len(raw) < 8 {

			return 0, fmt.Errorf(
				"truncated processor relationship",
			)
		}

		kind := binary.LittleEndian.Uint32(raw[:4])
		size := binary.LittleEndian.Uint32(raw[4:8])

		if kind != relationship ||
			size < 8 ||
			uint64(size) > uint64(len(raw)) {

			return 0, fmt.Errorf(
				"invalid processor relationship",
			)
		}

		count++

		raw = raw[int(size):]
	}

	runtime.KeepAlive(words)

	return count, nil
}

func positiveMHz(value uint32) *uint32 {

	if value == 0 || value > 100000 {

		return nil
	}

	return &value
}

func readCPUClocks(
	groups uint16,
	logical uint32,
) []ipc.CPUClockInformation {

	// The legacy processor power interface does not
	// provide an unambiguous group-aware identity.
	if groups != 1 ||
		logical == 0 ||
		logical > 64 ||
		getProcessorPower.Find() != nil {

		return nil
	}

	values := make(
		[]processorPowerInformation,
		logical,
	)

	var pin runtime.Pinner

	pin.Pin(&values[0])
	defer pin.Unpin()

	size := uintptr(len(values)) *
		unsafe.Sizeof(values[0])

	rc, _, _ := getProcessorPower.Call(
		processorInformation,
		0,
		0,
		uintptr(unsafe.Pointer(&values[0])),
		size,
	)

	runtime.KeepAlive(values)

	if uint32(rc) != 0 {

		return nil
	}

	result := make(
		[]ipc.CPUClockInformation,
		0,
		logical,
	)

	seen := make(map[uint32]bool)

	for _, value := range values {

		if value.Number >= 64 ||
			seen[value.Number] ||
			value.MaxMHz == 0 {

			return nil
		}

		seen[value.Number] = true

		result = append(
			result,
			ipc.CPUClockInformation{
				Group:            0,
				LogicalProcessor: value.Number,
				ReportedMHz:      positiveMHz(value.CurrentMHz),
				MaximumMHz:       positiveMHz(value.MaxMHz),
				LimitMHz:         positiveMHz(value.MHzLimit),
			},
		)
	}

	return result
}

func ReadCPUHardware() (*ipc.CPUHardwareSnapshot, error) {

	if err := getProcessorCount.Find(); err != nil {

		return nil, err
	}

	if err := getGroupCount.Find(); err != nil {

		return nil, err
	}

	logical, _, _ := getProcessorCount.Call(
		allProcessorGroups,
	)

	groups, _, _ := getGroupCount.Call()

	if logical == 0 ||
		logical > 65536 ||
		groups == 0 ||
		groups > 1024 {

		return nil, fmt.Errorf(
			"invalid Windows processor inventory",
		)
	}

	cores, coreErr := countTopologyRecords(
		relationCore,
	)

	packages, packageErr := countTopologyRecords(
		relationPackage,
	)

	if coreErr != nil ||
		cores > uint32(logical) {

		cores = 0
	}

	if packageErr != nil ||
		packages > uint32(logical) ||
		(cores > 0 && packages > cores) {

		packages = 0
	}

	result := &ipc.CPUHardwareSnapshot{
		Source:            "Win32",
		MeasuredAt:        time.Now().UTC().Format(time.RFC3339Nano),
		ActiveCores:       cores,
		ActivePackages:    packages,
		LogicalProcessors: uint32(logical),
		ProcessorGroups:   uint16(groups),
	}

	result.Clocks = readCPUClocks(
		result.ProcessorGroups,
		result.LogicalProcessors,
	)

	if len(result.Clocks) > 0 {

		result.ClockSource = "CallNtPowerInformation"
	}

	return result, nil
}
