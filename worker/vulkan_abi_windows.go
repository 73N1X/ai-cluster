//go:build windows && amd64

package main

import "unsafe"

const (
	vkStructureApplicationInfo    uint32 = 0
	vkStructureInstanceCreateInfo uint32 = 1

	vkStructurePhysicalDeviceProperties2       uint32 = 1000059001
	vkStructurePhysicalDeviceMemoryProperties2 uint32 = 1000059006
	vkStructurePhysicalDeviceIDProperties      uint32 = 1000071004
	vkStructurePhysicalDevicePCIBusInfo        uint32 = 1000212000
	vkStructurePhysicalDeviceMemoryBudget      uint32 = 1000237000

	vkQueueComputeBit          uint32 = 0x00000002
	vkMemoryHeapDeviceLocalBit uint32 = 0x00000001
)

type vkApplicationInfo struct {
	SType uint32
	PNext unsafe.Pointer

	ApplicationName    *byte
	ApplicationVersion uint32

	EngineName    *byte
	EngineVersion uint32

	APIVersion uint32
}

type vkInstanceCreateInfo struct {
	SType uint32
	PNext unsafe.Pointer

	Flags uint32

	ApplicationInfo *vkApplicationInfo

	EnabledLayerCount uint32
	EnabledLayerNames unsafe.Pointer

	EnabledExtensionCount uint32
	EnabledExtensionNames unsafe.Pointer
}

type vkPhysicalDeviceProperties struct {
	APIVersion    uint32
	DriverVersion uint32
	VendorID      uint32
	DeviceID      uint32
	DeviceType    uint32

	DeviceName        [256]byte
	PipelineCacheUUID [16]byte

	// Aligned storage for the remaining native Vulkan
	// limits and sparse properties. Never passed as an array.
	RemainingProperties [128]uint64
}

type vkPhysicalDeviceProperties2 struct {
	SType uint32
	PNext unsafe.Pointer

	Properties vkPhysicalDeviceProperties
}

type vkPhysicalDeviceIDProperties struct {
	SType uint32
	PNext unsafe.Pointer

	DeviceUUID [16]byte
	DriverUUID [16]byte

	DeviceLUID      [8]byte
	DeviceNodeMask  uint32
	DeviceLUIDValid uint32
}

type vkMemoryType struct {
	PropertyFlags uint32
	HeapIndex     uint32
}

type vkMemoryHeap struct {
	Size  uint64
	Flags uint32
}

type vkPhysicalDeviceMemoryProperties struct {
	MemoryTypeCount uint32
	MemoryTypes     [32]vkMemoryType

	MemoryHeapCount uint32
	MemoryHeaps     [16]vkMemoryHeap
}

type vkPhysicalDeviceMemoryProperties2 struct {
	SType uint32
	PNext unsafe.Pointer

	MemoryProperties vkPhysicalDeviceMemoryProperties
}

type vkPhysicalDeviceMemoryBudgetProperties struct {
	SType uint32
	PNext unsafe.Pointer

	HeapBudget [16]uint64
	HeapUsage  [16]uint64
}

type vkQueueFamilyProperties struct {
	QueueFlags         uint32
	QueueCount         uint32
	TimestampValidBits uint32

	MinImageTransferGranularity [3]uint32
}

type vkExtensionProperties struct {
	ExtensionName [256]byte
	SpecVersion   uint32
}

type vkPhysicalDevicePCIBusInfo struct {
	SType uint32
	PNext unsafe.Pointer

	Domain   uint32
	Bus      uint32
	Device   uint32
	Function uint32
}
