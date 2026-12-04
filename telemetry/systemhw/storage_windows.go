//go:build windows && amd64

package systemhw

import (
	"ai-cluster/ipc"
	"bytes"
	"encoding/binary"
	"fmt"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var queryDosDevices = kernel.NewProc("QueryDosDeviceW")

const (
	ioctlStorageQueryProperty   = 0x002d1400
	ioctlStorageGetDeviceNumber = 0x002d1080

	storageDeviceProperty                 = 0
	storageDeviceProtocolSpecificProperty = 50

	storageBusNVMe = 17

	storageProtocolNVMe = 3
	nvmeDataTypeLogPage = 2
	nvmeHealthLogPage   = 2

	protocolHeaderSize     = 40
	protocolDescriptorSize = 48
)

func physicalDriveNumbers() ([]uint32, error) {

	if err := queryDosDevices.Find(); err != nil {
		return nil, err
	}

	for capacity := 16384; capacity <= 262144; capacity *= 2 {

		buffer := make([]uint16, capacity)

		var pin runtime.Pinner

		pin.Pin(&buffer[0])

		count, _, callErr := queryDosDevices.Call(
			0,
			uintptr(unsafe.Pointer(&buffer[0])),
			uintptr(len(buffer)),
		)

		runtime.KeepAlive(buffer)
		pin.Unpin()

		if count == 0 {

			if callErr == windows.ERROR_INSUFFICIENT_BUFFER {
				continue
			}

			return nil, callErr
		}

		if count > uintptr(len(buffer)) {
			return nil, fmt.Errorf("invalid DOS device list")
		}

		seen := make(map[uint32]bool)

		start := 0

		for i, value := range buffer[:int(count)] {

			if value != 0 {
				continue
			}

			if i == start {
				break
			}

			name := windows.UTF16ToString(
				buffer[start:i],
			)

			start = i + 1

			if !strings.HasPrefix(
				name, "PhysicalDrive",
			) {
				continue
			}

			suffix := strings.TrimPrefix(
				name, "PhysicalDrive",
			)

			number, err := strconv.ParseUint(
				suffix, 10, 32,
			)

			if err != nil ||
				strconv.FormatUint(number, 10) != suffix {

				continue
			}

			seen[uint32(number)] = true
		}

		if len(seen) > 128 {
			return nil, fmt.Errorf("too many physical drives")
		}

		result := make([]uint32, 0, len(seen))

		for number := range seen {
			result = append(result, number)
		}

		sort.Slice(result, func(i, j int) bool {
			return result[i] < result[j]
		})

		return result, nil
	}

	return nil, fmt.Errorf("DOS device list exceeds limit")
}

func storageIOCTL(
	handle windows.Handle,
	code uint32,
	input []byte,
	output []byte,
) (int, error) {

	var in *byte

	if len(input) > 0 {
		in = &input[0]
	}

	if len(output) == 0 {
		return 0, fmt.Errorf("empty storage output buffer")
	}

	var returned uint32
	var pin runtime.Pinner

	if in != nil {
		pin.Pin(in)
	}

	pin.Pin(&output[0])
	pin.Pin(&returned)

	defer pin.Unpin()

	err := windows.DeviceIoControl(
		handle,
		code,
		in,
		uint32(len(input)),
		&output[0],
		uint32(len(output)),
		&returned,
		nil,
	)

	runtime.KeepAlive(input)
	runtime.KeepAlive(output)

	if err != nil {
		return 0, err
	}

	if returned > uint32(len(output)) {
		return 0, fmt.Errorf("invalid storage response size")
	}

	return int(returned), nil
}

func verifyDriveNumber(
	handle windows.Handle,
	expected uint32,
) bool {

	var data [12]byte

	size, err := storageIOCTL(
		handle,
		ioctlStorageGetDeviceNumber,
		nil,
		data[:],
	)

	return err == nil &&
		size == len(data) &&
		binary.LittleEndian.Uint32(data[0:4]) == 7 &&
		binary.LittleEndian.Uint32(data[4:8]) == expected
}

func descriptorString(
	data []byte,
	field int,
) string {

	offset := binary.LittleEndian.Uint32(
		data[field : field+4],
	)

	if offset < 36 ||
		uint64(offset) >= uint64(len(data)) {

		return ""
	}

	raw := data[int(offset):]

	end := bytes.IndexByte(raw, 0)

	if end < 0 {
		return ""
	}

	return cleanFirmwareString(string(raw[:end]))
}

func readDeviceDescriptor(
	handle windows.Handle,
) (uint32, string, string, error) {

	query := make([]byte, 12)

	binary.LittleEndian.PutUint32(
		query[0:4],
		storageDeviceProperty,
	)

	output := make([]byte, 4096)

	size, err := storageIOCTL(
		handle,
		ioctlStorageQueryProperty,
		query,
		output,
	)

	if err != nil {
		return 0, "", "", err
	}

	if size < 36 {
		return 0, "", "", fmt.Errorf("truncated disk descriptor")
	}

	data := output[:size]

	reported := binary.LittleEndian.Uint32(data[4:8])

	if reported < 36 ||
		uint64(reported) > uint64(len(data)) {

		return 0, "", "", fmt.Errorf("invalid disk descriptor")
	}

	data = data[:int(reported)]

	bus := binary.LittleEndian.Uint32(
		data[28:32],
	)

	model := descriptorString(data, 16)
	firmware := descriptorString(data, 20)

	// SerialNumberOffset is deliberately not read.

	return bus, model, firmware, nil
}

func readNVMeHealth(
	handle windows.Handle,
) (*ipc.NVMeHealthInformation, error) {

	buffer := make(
		[]byte,
		protocolDescriptorSize+nvmeHealthLogSize,
	)

	binary.LittleEndian.PutUint32(
		buffer[0:4],
		storageDeviceProtocolSpecificProperty,
	)

	binary.LittleEndian.PutUint32(
		buffer[8:12],
		storageProtocolNVMe,
	)

	binary.LittleEndian.PutUint32(
		buffer[12:16],
		nvmeDataTypeLogPage,
	)

	binary.LittleEndian.PutUint32(
		buffer[16:20],
		nvmeHealthLogPage,
	)

	binary.LittleEndian.PutUint32(
		buffer[24:28],
		protocolHeaderSize,
	)

	binary.LittleEndian.PutUint32(
		buffer[28:32],
		nvmeHealthLogSize,
	)

	size, err := storageIOCTL(
		handle,
		ioctlStorageQueryProperty,
		buffer,
		buffer,
	)

	if err != nil {
		return nil, err
	}

	if size < protocolDescriptorSize {

		return nil, fmt.Errorf(
			"truncated NVMe descriptor",
		)
	}

	data := buffer[:size]

	if binary.LittleEndian.Uint32(data[0:4]) != protocolDescriptorSize ||
		binary.LittleEndian.Uint32(data[4:8]) != protocolDescriptorSize ||
		binary.LittleEndian.Uint32(data[8:12]) != storageProtocolNVMe ||
		binary.LittleEndian.Uint32(data[12:16]) != nvmeDataTypeLogPage {

		return nil, fmt.Errorf(
			"unexpected NVMe response descriptor",
		)
	}

	offset := uint64(
		binary.LittleEndian.Uint32(data[24:28]),
	)

	length := uint64(
		binary.LittleEndian.Uint32(data[28:32]),
	)

	start := offset + 8

	if offset < protocolHeaderSize ||
		length < nvmeHealthLogSize ||
		start > uint64(len(data)) ||
		length > uint64(len(data))-start {

		return nil, fmt.Errorf(
			"invalid NVMe payload boundaries",
		)
	}

	return ParseNVMeHealthLog(
		data[int(start) : int(start)+nvmeHealthLogSize],
	)
}

func samplePhysicalDrive(
	number uint32,
) (*ipc.StorageDeviceInformation, bool, bool) {

	name := fmt.Sprintf(
		"PhysicalDrive%d",
		number,
	)

	path, err := windows.UTF16PtrFromString(
		`\\.\` + name,
	)

	if err != nil {
		return nil, false, false
	}

	// Metadata-only access. No raw disk writes,
	// administrative escalation or firmware commands.
	handle, err := windows.CreateFile(
		path,
		0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil,
		windows.OPEN_EXISTING,
		0,
		0,
	)

	if err != nil {
		return nil, false, false
	}

	defer windows.CloseHandle(handle)

	if !verifyDriveNumber(handle, number) {
		return nil, false, false
	}

	bus, model, firmware, err :=
		readDeviceDescriptor(handle)

	if err != nil {
		return nil, false, false
	}

	if bus != storageBusNVMe {
		return nil, true, false
	}

	result := &ipc.StorageDeviceInformation{
		DeviceNumber: number,
		DeviceName:   name,
		Model:        model,
		Firmware:     firmware,
		BusType:      "NVMe",
		Source:       "WindowsStorage",
	}

	health, err := readNVMeHealth(handle)

	if !verifyDriveNumber(handle, number) {
		return nil, false, false
	}

	if err == nil {
		result.NVMe = health
	}

	result.MeasuredAt = time.Now().UTC().
		Format(time.RFC3339Nano)

	return result, true, true
}

func ReadStorageHardware() (
	*ipc.StorageHardwareSnapshot,
	error,
) {

	devices, err := physicalDriveNumbers()

	if err != nil {
		return nil, err
	}

	result := &ipc.StorageHardwareSnapshot{
		Source: "WindowsStorage",
		MeasuredAt: time.Now().UTC().
			Format(time.RFC3339Nano),
		EnumeratedDevices: uint32(len(devices)),
		Devices:           make([]ipc.StorageDeviceInformation, 0),
	}

	for _, number := range devices {

		device, classified, nvme :=
			samplePhysicalDrive(number)

		if !classified {
			result.UnclassifiedDevices++
			continue
		}

		if !nvme {
			continue
		}

		result.NVMeDevices++

		if device == nil || device.NVMe == nil {
			result.NVMeQueryFailures++
		}

		if device != nil {
			result.Devices = append(
				result.Devices,
				*device,
			)
		}
	}

	return result, nil
}
