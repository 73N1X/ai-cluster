//go:build windows && amd64

package nvapi

import "unsafe"

type logicalGPUData struct {
	Version       uint32
	Padding       uint32
	AdapterID     uintptr
	PhysicalCount uint32
	Padding2      uint32
	Handles       [64]uintptr
	Reserved      [8]uint32
}

type nativeDomain struct {
	Flags uint32
	Value uint32
}

type utilizationData struct {
	Version uint32
	Flags   uint32
	Domains [8]nativeDomain
}

type clockData struct {
	Version   uint32
	ClockType uint32
	Domains   [32]nativeDomain
}

type thermalSensor struct {
	Controller int32
	DefaultMin int32
	DefaultMax int32
	Current    int32
	Target     int32
}

type thermalData struct {
	Version uint32
	Count   uint32
	Sensors [3]thermalSensor
}

var (
	_ [568 - int(unsafe.Sizeof(logicalGPUData{}))]byte
	_ [int(unsafe.Sizeof(logicalGPUData{})) - 568]byte

	_ [72 - int(unsafe.Sizeof(utilizationData{}))]byte
	_ [int(unsafe.Sizeof(utilizationData{})) - 72]byte

	_ [264 - int(unsafe.Sizeof(clockData{}))]byte
	_ [int(unsafe.Sizeof(clockData{})) - 264]byte

	_ [68 - int(unsafe.Sizeof(thermalData{}))]byte
	_ [int(unsafe.Sizeof(thermalData{})) - 68]byte

	_ [8 - int(unsafe.Offsetof(logicalGPUData{}.AdapterID))]byte
	_ [int(unsafe.Offsetof(logicalGPUData{}.AdapterID)) - 8]byte

	_ [16 - int(unsafe.Offsetof(logicalGPUData{}.PhysicalCount))]byte
	_ [int(unsafe.Offsetof(logicalGPUData{}.PhysicalCount)) - 16]byte

	_ [24 - int(unsafe.Offsetof(logicalGPUData{}.Handles))]byte
	_ [int(unsafe.Offsetof(logicalGPUData{}.Handles)) - 24]byte

	_ [8 - int(unsafe.Offsetof(utilizationData{}.Domains))]byte
	_ [int(unsafe.Offsetof(utilizationData{}.Domains)) - 8]byte

	_ [8 - int(unsafe.Offsetof(clockData{}.Domains))]byte
	_ [int(unsafe.Offsetof(clockData{}.Domains)) - 8]byte

	_ [8 - int(unsafe.Offsetof(thermalData{}.Sensors))]byte
	_ [int(unsafe.Offsetof(thermalData{}.Sensors)) - 8]byte
)

func version(size uintptr, revision uint32) uint32 {
	return uint32(size) | revision<<16
}
