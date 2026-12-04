//go:build windows && amd64

package main

import (
	"ai-cluster/ipc"
	"fmt"
	"golang.org/x/sys/windows"
	"math"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

const adlxMappingBDF = 2

type adlxProvider struct {
	system    uintptr
	mapping   uintptr
	terminate *windows.LazyProc
}

func adlxMethod(object uintptr, slot int) uintptr {

	if object == 0 {
		return 0
	}

	table := *(*uintptr)(
		unsafe.Pointer(object),
	)

	if table == 0 {
		return 0
	}

	return *(*uintptr)(
		unsafe.Pointer(
			table + uintptr(slot)*unsafe.Sizeof(uintptr(0)),
		),
	)
}

func adlxCall(
	object uintptr,
	slot int,
	args ...uintptr,
) uintptr {

	address := adlxMethod(object, slot)

	if address == 0 {
		return ^uintptr(0)
	}

	values := make([]uintptr, 0, len(args)+1)
	values = append(values, object)
	values = append(values, args...)

	result, _, _ := syscall.SyscallN(address, values...)

	return result
}

func adlxOutput(
	object uintptr,
	slot int,
	output unsafe.Pointer,
) uintptr {

	address := adlxMethod(object, slot)

	if address == 0 || output == nil {
		return ^uintptr(0)
	}

	var pin runtime.Pinner

	pin.Pin(output)

	defer pin.Unpin()

	result, _, _ := syscall.SyscallN(
		address,
		object,
		uintptr(output),
	)

	return result
}

func adlxObjectOutput(
	object uintptr,
	slot int,
	input uintptr,
	output unsafe.Pointer,
) uintptr {

	address := adlxMethod(object, slot)

	if address == 0 || output == nil {
		return ^uintptr(0)
	}

	var pin runtime.Pinner

	pin.Pin(output)

	defer pin.Unpin()

	result, _, _ := syscall.SyscallN(
		address,
		object,
		input,
		uintptr(output),
	)

	return result
}

func adlxOK(result uintptr) bool {
	// ADLX_OK = 0.
	// Optional measurements require a successful result.
	return int32(result) == 0
}

func adlxRelease(object uintptr) {
	if object != 0 {
		adlxCall(object, 1)
	}
}

func openADLXProvider() *adlxProvider {
	dll := windows.NewLazySystemDLL("amdadlx64.dll")

	if err := dll.Load(); err != nil {
		fmt.Fprintf(os.Stderr, "[ADLX] DLL load: %v\n", err)
		return nil
	}

	query := dll.NewProc("ADLXQueryFullVersion")
	init2 := dll.NewProc("ADLXInitialize2")
	init1 := dll.NewProc("ADLXInitialize")
	terminate := dll.NewProc("ADLXTerminate")

	if err := query.Find(); err != nil {
		fmt.Fprintf(os.Stderr, "[ADLX] Version export: %v\n", err)
		return nil
	}

	if err := terminate.Find(); err != nil {
		fmt.Fprintf(os.Stderr, "[ADLX] Terminate export: %v\n", err)
		return nil
	}

	var version uint64
	var system, mapping uintptr

	var pin runtime.Pinner
	pin.Pin(&version)
	pin.Pin(&system)
	pin.Pin(&mapping)
	defer pin.Unpin()

	rc, _, _ := query.Call(
		uintptr(unsafe.Pointer(&version)),
	)

	if !adlxOK(rc) || version == 0 {
		fmt.Fprintf(
			os.Stderr,
			"[ADLX] Query failed: rc=%d version=0x%016x\n",
			int32(rc), version,
		)
		return nil
	}

	const supportedVersion uint64 = 0x0001000400000079
	const minimumVersion uint64 = 0x0001000400000000

	// Experimental support targets ADLX 1.4 interfaces.
	if version < minimumVersion || version>>48 != 1 {
		fmt.Fprintf(
			os.Stderr,
			"[ADLX] Unvalidated runtime: 0x%016x\n",
			version,
		)
		return nil
	}

	requested := version
	if requested > supportedVersion {
		requested = supportedVersion
	}

	initializer := ""

	switch {
	case init2.Find() == nil:
		initializer = "ADLXInitialize2"

		rc, _, _ = init2.Call(
			uintptr(requested),
			uintptr(unsafe.Pointer(&system)),
			uintptr(unsafe.Pointer(&mapping)),
		)

	case init1.Find() == nil:
		initializer = "ADLXInitialize"

		rc, _, _ = init1.Call(
			uintptr(requested),
			uintptr(unsafe.Pointer(&system)),
		)

	default:
		fmt.Fprintln(os.Stderr, "[ADLX] No supported initializer")
		return nil
	}

	fmt.Fprintf(
		os.Stderr,
		"[ADLX] initializer=%s runtime=0x%016x requested=0x%016x rc=%d system=%t mapping=%t\n",
		initializer, version, requested,
		int32(rc), system != 0, mapping != 0,
	)

	if !adlxOK(rc) {
		return nil
	}

	if system == 0 {
		terminate.Call()
		return nil
	}

	return &adlxProvider{
		system:    system,
		mapping:   mapping,
		terminate: terminate,
	}
}

func (p *adlxProvider) close() {

	if p != nil && p.terminate != nil {
		p.terminate.Call()
	}
}

func adlxSupported(
	support uintptr,
	slot int,
) bool {

	var value uint8

	rc := adlxOutput(support, slot, unsafe.Pointer(&value))

	runtime.KeepAlive(&value)

	return adlxOK(rc) && value != 0
}

func adlxReadDouble(
	support uintptr,
	supportSlot int,
	metrics uintptr,
	metricSlot int,
	minimum float64,
	maximum float64,
) *float64 {

	if !adlxSupported(support, supportSlot) {
		return nil
	}

	var value float64

	rc := adlxOutput(metrics, metricSlot, unsafe.Pointer(&value))

	runtime.KeepAlive(&value)

	if !adlxOK(rc) ||
		math.IsNaN(value) ||
		math.IsInf(value, 0) ||
		value < minimum ||
		value > maximum {

		return nil
	}

	return sensorPtr(value)
}

func adlxReadInt(
	support uintptr,
	supportSlot int,
	metrics uintptr,
	metricSlot int,
	maximum int32,
) *uint64 {

	if !adlxSupported(support, supportSlot) {
		return nil
	}

	var value int32

	rc := adlxOutput(metrics, metricSlot, unsafe.Pointer(&value))

	runtime.KeepAlive(&value)

	if !adlxOK(rc) || value < 0 || value > maximum {
		return nil
	}

	return sensorPtr(uint64(value))
}

func (p *adlxProvider) pciIdentity(
	gpu uintptr,
) string {

	if p.mapping == 0 {
		return ""
	}

	var bus, device, function int32

	var pin runtime.Pinner

	pin.Pin(&bus)
	pin.Pin(&device)
	pin.Pin(&function)

	defer pin.Unpin()

	rc := adlxCall(
		p.mapping,
		adlxMappingBDF,
		gpu,
		uintptr(unsafe.Pointer(&bus)),
		uintptr(unsafe.Pointer(&device)),
		uintptr(unsafe.Pointer(&function)),
	)

	runtime.KeepAlive(&bus)
	runtime.KeepAlive(&device)
	runtime.KeepAlive(&function)

	if !adlxOK(rc) ||
		bus < 0 || bus > 255 ||
		device < 0 || device > 31 ||
		function < 0 || function > 7 {

		return ""
	}

	return fmt.Sprintf(
		"%02x:%02x.%x",
		bus, device, function,
	)
}

func (p *adlxProvider) sampleGPU(
	services uintptr,
	gpu uintptr,
) *ipc.GPUSensors {

	pci := p.pciIdentity(gpu)
	luid, _, _ := adlxReadAdapterLUID(gpu)

	// Preserve adapter identity without inventing a node mask.
	if pci == "" && luid == "" {
		return nil
	}

	var support uintptr

	rc := adlxObjectOutput(services, adlxPerformanceMonitoringServices_GetSupportedGPUMetrics, gpu, unsafe.Pointer(&support))

	if !adlxOK(rc) || support == 0 {
		return nil
	}

	defer adlxRelease(support)

	var metrics uintptr

	rc = adlxObjectOutput(services, adlxPerformanceMonitoringServices_GetCurrentGPUMetrics, gpu, unsafe.Pointer(&metrics))

	if !adlxOK(rc) || metrics == 0 {
		return nil
	}

	defer adlxRelease(metrics)

	sample := &ipc.GPUSensors{
		Source:      "ADLX",
		PCIBusID:    pci,
		AdapterLUID: luid,
		MeasuredAt:  time.Now().UTC().Format(time.RFC3339Nano),
	}

	sample.UtilizationPct = adlxReadDouble(
		support, adlxGPUMetricsSupport_IsSupportedGPUUsage,
		metrics, adlxGPUMetrics_GPUUsage,
		0, 100,
	)

	sample.TemperatureC = adlxReadDouble(
		support, adlxGPUMetricsSupport_IsSupportedGPUTemperature,
		metrics, adlxGPUMetrics_GPUTemperature,
		-40, 150,
	)

	sample.HotspotC = adlxReadDouble(
		support, adlxGPUMetricsSupport_IsSupportedGPUHotspotTemperature,
		metrics, adlxGPUMetrics_GPUHotspotTemperature,
		-40, 180,
	)

	sample.PowerW = adlxReadDouble(
		support, adlxGPUMetricsSupport_IsSupportedGPUTotalBoardPower,
		metrics, adlxGPUMetrics_GPUTotalBoardPower,
		0, 2000,
	)

	sample.CoreClockMHz = adlxReadInt(
		support, adlxGPUMetricsSupport_IsSupportedGPUClockSpeed,
		metrics, adlxGPUMetrics_GPUClockSpeed,
		100000,
	)

	sample.MemoryClockMHz = adlxReadInt(
		support, adlxGPUMetricsSupport_IsSupportedGPUVRAMClockSpeed,
		metrics, adlxGPUMetrics_GPUVRAMClockSpeed,
		100000,
	)

	sample.FanRPM = adlxReadInt(
		support, adlxGPUMetricsSupport_IsSupportedGPUFanSpeed,
		metrics, adlxGPUMetrics_GPUFanSpeed,
		100000,
	)

	sample.MemoryUsedMB = adlxReadInt(
		support, adlxGPUMetricsSupport_IsSupportedGPUVRAM,
		metrics, adlxGPUMetrics_GPUVRAM,
		1048576,
	)

	adlxCollectAdditionalMetrics(sample, support, metrics)

	return sample
}

func (p *adlxProvider) sample() []ipc.GPUSensors {

	if p == nil {
		return nil
	}

	var services uintptr

	rc := adlxOutput(p.system, adlxSystem_GetPerformanceMonitoringServices, unsafe.Pointer(&services))

	if !adlxOK(rc) || services == 0 {
		return nil
	}

	defer adlxRelease(services)

	var list uintptr

	rc = adlxOutput(p.system, adlxSystem_GetGPUs, unsafe.Pointer(&list))

	if !adlxOK(rc) || list == 0 {
		return nil
	}

	defer adlxRelease(list)

	begin := adlxCall(list, adlxGPUList_Begin)
	end := adlxCall(list, adlxGPUList_End)

	if end < begin || end-begin > 64 {
		return nil
	}

	result := make([]ipc.GPUSensors, 0)

	for i := begin; i < end; i++ {

		var gpu uintptr

		rc := adlxObjectOutput(list, adlxGPUList_At_GPUList, i, unsafe.Pointer(&gpu))

		if !adlxOK(rc) || gpu == 0 {
			continue
		}

		sample := p.sampleGPU(services, gpu)

		adlxRelease(gpu)

		if sample != nil {
			result = append(result, *sample)
		}
	}

	return result
}
