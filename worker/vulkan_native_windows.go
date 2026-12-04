//go:build windows && amd64

package main

import (
	"ai-cluster/protocol"
	"encoding/hex"
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type vulkanInstanceFunctions struct {
	getFeatures uintptr

	enumerateDevices    uintptr
	getProperties       uintptr
	getMemory           uintptr
	getQueues           uintptr
	enumerateExtensions uintptr
	destroyInstance     uintptr
}

func probeVulkan() protocol.VulkanTelemetry {
	result := protocol.VulkanTelemetry{
		MeasuredAt: time.Now().UTC(),
	}

	fail := func(err error) protocol.VulkanTelemetry {
		result.Initialized = false
		result.Devices = nil
		result.Error = err.Error()
		return result
	}

	loader, err := openVulkanLoader()

	if err != nil {
		return fail(err)
	}

	enumerateVersion, err := loader.resolve(
		0, "vkEnumerateInstanceVersion",
	)

	if err != nil {
		return fail(err)
	}

	var version uint32

	code, _, _ := syscall.SyscallN(
		enumerateVersion,
		uintptr(unsafe.Pointer(&version)),
	)

	if err := vkCheck(
		"vkEnumerateInstanceVersion", code,
	); err != nil {
		return fail(err)
	}

	result.InstanceAPIVersion = version

	if version < protocol.VulkanAPIVersion12 ||
		version>>29 != 0 {
		return fail(fmt.Errorf(
			"Vulkan 1.2 or newer required",
		))
	}

	createInstance, err := loader.resolve(
		0, "vkCreateInstance",
	)

	if err != nil {
		return fail(err)
	}

	appName, _ := syscall.BytePtrFromString(
		"AI Cluster",
	)

	appInfo := vkApplicationInfo{
		SType:              vkStructureApplicationInfo,
		ApplicationName:    appName,
		ApplicationVersion: 1,
		APIVersion:         version,
	}

	var instancePin runtime.Pinner

	instancePin.Pin(appName)
	instancePin.Pin(&appInfo)

	defer instancePin.Unpin()

	createInfo := vkInstanceCreateInfo{
		SType:           vkStructureInstanceCreateInfo,
		ApplicationInfo: &appInfo,
	}

	var instance uintptr

	code, _, _ = syscall.SyscallN(
		createInstance,
		uintptr(unsafe.Pointer(&createInfo)),
		0,
		uintptr(unsafe.Pointer(&instance)),
	)

	runtime.KeepAlive(appName)
	runtime.KeepAlive(appInfo)
	runtime.KeepAlive(createInfo)

	if err := vkCheck(
		"vkCreateInstance", code,
	); err != nil {
		return fail(err)
	}

	if instance == 0 {
		return fail(fmt.Errorf("null Vulkan instance"))
	}

	destroy, err := loader.resolve(
		instance, "vkDestroyInstance",
	)

	if err != nil {
		return fail(err)
	}

	defer syscall.SyscallN(destroy, instance, 0)

	funcs := vulkanInstanceFunctions{
		destroyInstance: destroy,
	}

	procedures := []struct {
		name   string
		target *uintptr
	}{
		{"vkEnumeratePhysicalDevices", &funcs.enumerateDevices},
		{"vkGetPhysicalDeviceProperties2", &funcs.getProperties},
		{"vkGetPhysicalDeviceFeatures2", &funcs.getFeatures},

		{"vkGetPhysicalDeviceMemoryProperties2", &funcs.getMemory},
		{"vkGetPhysicalDeviceQueueFamilyProperties", &funcs.getQueues},
		{"vkEnumerateDeviceExtensionProperties", &funcs.enumerateExtensions},
	}

	for _, proc := range procedures {

		address, err := loader.resolve(
			instance, proc.name,
		)

		if err != nil {
			return fail(err)
		}

		*proc.target = address
	}

	var count uint32

	code, _, _ = syscall.SyscallN(
		funcs.enumerateDevices,
		instance,
		uintptr(unsafe.Pointer(&count)),
		0,
	)

	if err := vkCheck(
		"vkEnumeratePhysicalDevices", code,
	); err != nil {
		return fail(err)
	}

	if count == 0 || count > 32 {
		return fail(fmt.Errorf(
			"invalid Vulkan device count: %d", count,
		))
	}

	devices := make([]uintptr, count)

	code, _, _ = syscall.SyscallN(
		funcs.enumerateDevices,
		instance,
		uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&devices[0])),
	)

	if err := vkCheck(
		"vkEnumeratePhysicalDevices", code,
	); err != nil {
		return fail(err)
	}

	if count == 0 || int(count) > len(devices) {
		return fail(fmt.Errorf(
			"invalid enumerated Vulkan device count",
		))
	}

	for i, handle := range devices[:count] {

		if handle == 0 {
			continue
		}

		device, err := probeVulkanDevice(
			&funcs, handle, i,
		)

		if err != nil {
			return fail(fmt.Errorf(
				"Vulkan device %d: %w", i, err,
			))
		}

		result.Devices = append(
			result.Devices, device,
		)
	}

	result.Initialized = len(result.Devices) > 0

	if !result.Initialized {
		result.Error = "No Vulkan devices available"
	}

	result.MeasuredAt = time.Now().UTC()

	return result
}

func vulkanUUID(id [16]byte) string {
	if id == ([16]byte{}) {
		return ""
	}

	return fmt.Sprintf(
		"GPU-%x-%x-%x-%x-%x",
		id[0:4],
		id[4:6],
		id[6:8],
		id[8:10],
		id[10:16],
	)
}

func probeVulkanDevice(
	funcs *vulkanInstanceFunctions,
	handle uintptr,
	index int,
) (protocol.VulkanDevice, error) {

	result := protocol.VulkanDevice{
		Index: index,
	}

	extensions, err := vulkanDeviceExtensions(
		funcs, handle,
	)

	if err != nil {
		return result, err
	}

	identity := vkPhysicalDeviceIDProperties{
		SType: vkStructurePhysicalDeviceIDProperties,
	}

	pci := vkPhysicalDevicePCIBusInfo{
		SType: vkStructurePhysicalDevicePCIBusInfo,
	}

	var propertiesPin runtime.Pinner

	propertiesPin.Pin(&identity)
	propertiesPin.Pin(&pci)

	defer propertiesPin.Unpin()

	if extensions["VK_EXT_pci_bus_info"] {
		identity.PNext = unsafe.Pointer(&pci)
	}

	props := vkPhysicalDeviceProperties2{
		SType: vkStructurePhysicalDeviceProperties2,
		PNext: unsafe.Pointer(&identity),
	}

	syscall.SyscallN(
		funcs.getProperties,
		handle,
		uintptr(unsafe.Pointer(&props)),
	)

	result.Name = strings.ToValidUTF8(
		strings.SplitN(
			string(props.Properties.DeviceName[:]),
			"\x00", 2,
		)[0],
		"",
	)

	result.UUID = vulkanUUID(identity.DeviceUUID)
	result.DriverUUID = hex.EncodeToString(
		identity.DriverUUID[:],
	)

	result.VendorID = props.Properties.VendorID
	result.DeviceID = props.Properties.DeviceID
	result.DeviceType = props.Properties.DeviceType
	result.APIVersion = props.Properties.APIVersion
	result.DriverVersion = props.Properties.DriverVersion

	if result.APIVersion >= protocol.VulkanAPIVersion12 &&
		result.APIVersion>>29 == 0 {

		result.StorageBuffer16BitAccess =
			vulkanSupports16BitStorage(funcs, handle)
	}

	if identity.DeviceLUIDValid != 0 {
		result.LUIDValid = true
		result.LUID = hex.EncodeToString(
			identity.DeviceLUID[:],
		)
		result.NodeMask = identity.DeviceNodeMask
	}

	if extensions["VK_EXT_pci_bus_info"] &&
		pci.Domain <= 0xffff &&
		pci.Bus <= 255 &&
		pci.Device <= 31 &&
		pci.Function <= 7 {

		result.PCIBusID = fmt.Sprintf(
			"%04x:%02x:%02x.%x",
			pci.Domain,
			pci.Bus,
			pci.Device,
			pci.Function,
		)
	}

	result.ComputeQueue, err = vulkanHasComputeQueue(
		funcs, handle,
	)

	if err != nil {
		return result, err
	}

	result.MemoryBudgetSupported =
		extensions["VK_EXT_memory_budget"]

	budget := vkPhysicalDeviceMemoryBudgetProperties{
		SType: vkStructurePhysicalDeviceMemoryBudget,
	}

	var memoryPin runtime.Pinner

	memoryPin.Pin(&budget)

	defer memoryPin.Unpin()

	memory := vkPhysicalDeviceMemoryProperties2{
		SType: vkStructurePhysicalDeviceMemoryProperties2,
	}

	if result.MemoryBudgetSupported {
		memory.PNext = unsafe.Pointer(&budget)
	}

	syscall.SyscallN(
		funcs.getMemory,
		handle,
		uintptr(unsafe.Pointer(&memory)),
	)

	native := memory.MemoryProperties

	if native.MemoryHeapCount > 16 ||
		native.MemoryTypeCount > 32 {

		return result, fmt.Errorf(
			"invalid Vulkan memory properties",
		)
	}

	heaps := make(
		[]vulkanMemoryHeap, 0, native.MemoryHeapCount,
	)

	for i := uint32(0); i < native.MemoryHeapCount; i++ {

		heap := native.MemoryHeaps[i]

		heaps = append(heaps, vulkanMemoryHeap{
			Size: heap.Size,

			DeviceLocal: heap.Flags&vkMemoryHeapDeviceLocalBit != 0,

			Budget: budget.HeapBudget[i],
			Usage:  budget.HeapUsage[i],
		})
	}

	accounting, err := calculateVulkanMemory(
		heaps, result.MemoryBudgetSupported,
	)

	if err != nil {
		return result, err
	}

	result.DeviceLocalBytes = accounting.Total
	result.MemoryBudgetBytes = accounting.Budget
	result.MemoryUsageBytes = accounting.Usage
	result.AvailableBudgetBytes = accounting.Available

	runtime.KeepAlive(identity)
	runtime.KeepAlive(pci)
	runtime.KeepAlive(budget)

	return result, nil
}
