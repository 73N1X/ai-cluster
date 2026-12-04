//go:build windows && amd64

package main

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type vulkanLoader struct {
	getInstanceProcAddr *windows.LazyProc
}

func openVulkanLoader() (*vulkanLoader, error) {
	dll := windows.NewLazySystemDLL("vulkan-1.dll")

	if err := dll.Load(); err != nil {
		return nil, fmt.Errorf(
			"Vulkan loader unavailable: %w", err,
		)
	}

	proc := dll.NewProc("vkGetInstanceProcAddr")

	if err := proc.Find(); err != nil {
		return nil, err
	}

	return &vulkanLoader{
		getInstanceProcAddr: proc,
	}, nil
}

func (l *vulkanLoader) resolve(
	instance uintptr,
	name string,
) (uintptr, error) {

	nativeName, err := syscall.BytePtrFromString(name)

	if err != nil {
		return 0, err
	}

	address, _, _ := l.getInstanceProcAddr.Call(
		instance,
		uintptr(unsafe.Pointer(nativeName)),
	)

	if address == 0 {
		return 0, fmt.Errorf(
			"Vulkan procedure unavailable: %s", name,
		)
	}

	return address, nil
}

func vkCheck(name string, result uintptr) error {
	code := int32(result)

	if code != 0 {
		return fmt.Errorf(
			"%s returned Vulkan error %d", name, code,
		)
	}

	return nil
}
