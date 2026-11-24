//go:build windows && amd64

package main

import "unsafe"

var (
	_ [48]byte = [unsafe.Sizeof(vkApplicationInfo{})]byte{}
	_ [64]byte = [unsafe.Sizeof(vkInstanceCreateInfo{})]byte{}

	_ [64]byte = [unsafe.Sizeof(vkPhysicalDeviceIDProperties{})]byte{}

	_ [8]byte  = [unsafe.Sizeof(vkMemoryType{})]byte{}
	_ [16]byte = [unsafe.Sizeof(vkMemoryHeap{})]byte{}

	_ [520]byte = [unsafe.Sizeof(vkPhysicalDeviceMemoryProperties{})]byte{}
	_ [536]byte = [unsafe.Sizeof(vkPhysicalDeviceMemoryProperties2{})]byte{}

	_ [272]byte = [unsafe.Sizeof(vkPhysicalDeviceMemoryBudgetProperties{})]byte{}

	_ [24]byte  = [unsafe.Sizeof(vkQueueFamilyProperties{})]byte{}
	_ [260]byte = [unsafe.Sizeof(vkExtensionProperties{})]byte{}

	_ [32]byte = [unsafe.Sizeof(vkPhysicalDevicePCIBusInfo{})]byte{}

	_ [16]byte  = [unsafe.Offsetof(vkPhysicalDeviceProperties2{}.Properties)]byte{}
	_ [20]byte  = [unsafe.Offsetof(vkPhysicalDeviceProperties{}.DeviceName)]byte{}
	_ [276]byte = [unsafe.Offsetof(vkPhysicalDeviceProperties{}.PipelineCacheUUID)]byte{}

	_ [264]byte = [unsafe.Offsetof(vkPhysicalDeviceMemoryProperties{}.MemoryHeaps)]byte{}
)
