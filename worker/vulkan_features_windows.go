//go:build windows && amd64

package main

import (
	"runtime"
	"syscall"
	"unsafe"
)

const (
	vkStructurePhysicalDeviceFeatures2        uint32 = 1000059000
	vkStructurePhysicalDeviceVulkan11Features uint32 = 49
)

type vkPhysicalDeviceFeatures2 struct {
	SType uint32
	PNext unsafe.Pointer

	Features [55]uint32
}

type vkPhysicalDeviceVulkan11Features struct {
	SType uint32
	PNext unsafe.Pointer

	StorageBuffer16BitAccess           uint32
	UniformAndStorageBuffer16BitAccess uint32
	StoragePushConstant16              uint32
	StorageInputOutput16               uint32

	Multiview                   uint32
	MultiviewGeometryShader     uint32
	MultiviewTessellationShader uint32

	VariablePointersStorageBuffer uint32
	VariablePointers              uint32

	ProtectedMemory        uint32
	SamplerYcbcrConversion uint32
	ShaderDrawParameters   uint32
}

func vulkanSupports16BitStorage(
	funcs *vulkanInstanceFunctions,
	handle uintptr,
) bool {

	features11 := vkPhysicalDeviceVulkan11Features{
		SType: vkStructurePhysicalDeviceVulkan11Features,
	}

	var pin runtime.Pinner

	pin.Pin(&features11)
	defer pin.Unpin()

	features := vkPhysicalDeviceFeatures2{
		SType: vkStructurePhysicalDeviceFeatures2,
		PNext: unsafe.Pointer(&features11),
	}

	syscall.SyscallN(
		funcs.getFeatures,
		handle,
		uintptr(unsafe.Pointer(&features)),
	)

	runtime.KeepAlive(features11)

	return features11.StorageBuffer16BitAccess != 0
}

var (
	_ [240]byte = [unsafe.Sizeof(vkPhysicalDeviceFeatures2{})]byte{}
	_ [64]byte  = [unsafe.Sizeof(vkPhysicalDeviceVulkan11Features{})]byte{}

	_ [16]byte = [unsafe.Offsetof(vkPhysicalDeviceVulkan11Features{}.StorageBuffer16BitAccess)]byte{}
)
