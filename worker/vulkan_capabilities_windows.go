//go:build windows && amd64

package main

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

func vulkanDeviceExtensions(
	funcs *vulkanInstanceFunctions,
	handle uintptr,
) (map[string]bool, error) {

	result := make(map[string]bool)

	var count uint32

	code, _, _ := syscall.SyscallN(
		funcs.enumerateExtensions,
		handle,
		0,
		uintptr(unsafe.Pointer(&count)),
		0,
	)

	if err := vkCheck(
		"vkEnumerateDeviceExtensionProperties", code,
	); err != nil {
		return nil, err
	}

	if count == 0 {
		return result, nil
	}

	if count > 4096 {
		return nil, fmt.Errorf(
			"invalid Vulkan extension count",
		)
	}

	extensions := make([]vkExtensionProperties, count)

	code, _, _ = syscall.SyscallN(
		funcs.enumerateExtensions,
		handle,
		0,
		uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&extensions[0])),
	)

	if err := vkCheck(
		"vkEnumerateDeviceExtensionProperties", code,
	); err != nil {
		return nil, err
	}

	if int(count) > len(extensions) {
		return nil, fmt.Errorf(
			"invalid Vulkan extension response",
		)
	}

	for _, extension := range extensions[:count] {

		name := strings.SplitN(
			string(extension.ExtensionName[:]),
			"\x00", 2,
		)[0]

		result[name] = true
	}

	return result, nil
}

func vulkanHasComputeQueue(
	funcs *vulkanInstanceFunctions,
	handle uintptr,
) (bool, error) {

	var count uint32

	syscall.SyscallN(
		funcs.getQueues,
		handle,
		uintptr(unsafe.Pointer(&count)),
		0,
	)

	if count == 0 {
		return false, nil
	}

	if count > 256 {
		return false, fmt.Errorf(
			"invalid Vulkan queue count",
		)
	}

	queues := make([]vkQueueFamilyProperties, count)

	syscall.SyscallN(
		funcs.getQueues,
		handle,
		uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&queues[0])),
	)

	if int(count) > len(queues) {
		return false, fmt.Errorf(
			"invalid Vulkan queue response",
		)
	}

	for _, queue := range queues[:count] {

		if queue.QueueCount > 0 &&
			queue.QueueFlags&vkQueueComputeBit != 0 {

			return true, nil
		}
	}

	return false, nil
}
