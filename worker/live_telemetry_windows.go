//go:build windows

package main

import (
	"ai-cluster/ipc"
	"bytes"
	"context"
	"encoding/json"
	"os"

	"strings"

	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var liveKernel32 = windows.NewLazySystemDLL("kernel32.dll")

var liveGetSystemTimes = liveKernel32.NewProc("GetSystemTimes")

var liveGlobalMemoryStatusEx = liveKernel32.NewProc("GlobalMemoryStatusEx")

var liveGetSystemPowerStatus = liveKernel32.NewProc("GetSystemPowerStatus")

type liveMemoryStatus struct {
	Length     uint32
	MemoryLoad uint32

	TotalPhys uint64
	AvailPhys uint64

	TotalPageFile uint64
	AvailPageFile uint64

	TotalVirtual uint64
	AvailVirtual uint64

	AvailExtendedVirtual uint64
}

type livePowerStatus struct {
	ACLineStatus       uint8
	BatteryFlag        uint8
	BatteryLifePercent uint8
	SystemStatusFlag   uint8

	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

func sampleWindowsCPUTimes() (cpuTimeSample, bool) {

	var idle, kernel, user windows.Filetime

	result, _, _ := liveGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idle)),
		uintptr(unsafe.Pointer(&kernel)),
		uintptr(unsafe.Pointer(&user)),
	)

	if result == 0 {
		return cpuTimeSample{}, false
	}

	ticks := func(t windows.Filetime) uint64 {
		return uint64(t.HighDateTime)<<32 |
			uint64(t.LowDateTime)
	}

	return cpuTimeSample{
		Idle:   ticks(idle),
		Kernel: ticks(kernel),
		User:   ticks(user),
	}, true
}

func sampleWindowsSystem(
	previous *cpuTimeSample,
) (*ipc.SystemSensors, *cpuTimeSample) {

	result := &ipc.SystemSensors{
		Source:     "Win32",
		MeasuredAt: time.Now().UTC().Format(time.RFC3339Nano),
	}

	var next *cpuTimeSample

	if current, ok := sampleWindowsCPUTimes(); ok {

		if previous != nil {
			result.CPULoadPct = cpuLoadBetween(
				*previous,
				current,
			)
		}

		next = &current
	}

	var memory liveMemoryStatus

	memory.Length = uint32(unsafe.Sizeof(memory))

	ok, _, _ := liveGlobalMemoryStatusEx.Call(
		uintptr(unsafe.Pointer(&memory)),
	)

	if ok != 0 &&
		memory.TotalPhys > 0 &&
		memory.AvailPhys <= memory.TotalPhys {

		result.RAMTotalMB = sensorPtr(
			memory.TotalPhys / 1048576,
		)

		result.RAMUsedMB = sensorPtr(
			(memory.TotalPhys - memory.AvailPhys) / 1048576,
		)
	}

	var power livePowerStatus

	ok, _, _ = liveGetSystemPowerStatus.Call(
		uintptr(unsafe.Pointer(&power)),
	)

	if ok != 0 {

		if power.ACLineStatus <= 1 {
			result.OnACPower = sensorPtr(
				power.ACLineStatus == 1,
			)
		}

		if power.BatteryFlag != 255 {

			present := power.BatteryFlag&128 == 0

			result.BatteryPresent = &present

			if present &&
				power.BatteryLifePercent <= 100 {

				result.BatteryPct = sensorPtr(
					float64(power.BatteryLifePercent),
				)
			}
		}
	}

	return result, next
}

func runSystemSensorLoop(
	ctx context.Context,
	cache *liveSensorCache,
) {

	var previous *cpuTimeSample
	var previousNetwork map[string]networkCounterSample

	runHardwareLoop(
		ctx,
		time.Second,
		func() {

			sample, next := sampleWindowsSystem(previous)

			previous = next

			if current, ok := sampleWindowsNetwork(); ok {

				sample.NetworkInterfaces,
					sample.PhysicalReceiveBytesPerSecond,
					sample.PhysicalTransmitBytesPerSecond =
					calculateNetworkSensors(
						previousNetwork,
						current,
					)

				previousNetwork = current

			} else {

				previousNetwork = nil
			}

			cache.mu.Lock()
			cache.system = sample
			cache.mu.Unlock()
		},
	)
}

// NVML is loaded only from the Windows system DLL
// directory. No current-directory DLL lookup.

type nvmlSensorProvider struct {
	dll      *windows.LazyDLL
	shutdown *windows.LazyProc
}

func openNVMLSensorProvider() *nvmlSensorProvider {

	dll := windows.NewLazySystemDLL("nvml.dll")

	initialize := dll.NewProc("nvmlInit_v2")
	shutdown := dll.NewProc("nvmlShutdown")

	if initialize.Find() != nil ||
		shutdown.Find() != nil {

		return nil
	}

	rc, _, _ := initialize.Call()

	if rc != 0 {
		return nil
	}

	return &nvmlSensorProvider{
		dll:      dll,
		shutdown: shutdown,
	}
}

func (p *nvmlSensorProvider) close() {

	if p != nil && p.shutdown != nil {

		p.shutdown.Call()
		p.shutdown = nil
	}
}

func collectNVMLSensors() []ipc.GPUSensors {

	provider := openNVMLSensorProvider()

	if provider == nil {
		return nil
	}

	defer provider.close()

	return provider.sample()
}

func (p *nvmlSensorProvider) sample() []ipc.GPUSensors {

	if p == nil || p.shutdown == nil {
		return nil
	}

	dll := p.dll

	var rc uintptr

	countProc := dll.NewProc("nvmlDeviceGetCount_v2")
	handleProc := dll.NewProc("nvmlDeviceGetHandleByIndex_v2")
	uuidProc := dll.NewProc("nvmlDeviceGetUUID")

	if countProc.Find() != nil ||
		handleProc.Find() != nil ||
		uuidProc.Find() != nil {

		return nil
	}

	var count uint32

	rc, _, _ = countProc.Call(
		uintptr(unsafe.Pointer(&count)),
	)

	if rc != 0 || count == 0 || count > 64 {
		return nil
	}

	result := make([]ipc.GPUSensors, 0, count)

	for index := uint32(0); index < count; index++ {

		var device uintptr

		rc, _, _ = handleProc.Call(
			uintptr(index),
			uintptr(unsafe.Pointer(&device)),
		)

		if rc != 0 || device == 0 {
			continue
		}

		var uuid [96]byte

		rc, _, _ = uuidProc.Call(
			device,
			uintptr(unsafe.Pointer(&uuid[0])),
			uintptr(len(uuid)),
		)

		if rc != 0 {
			continue
		}

		n := bytes.IndexByte(uuid[:], 0)

		if n <= 0 {
			continue
		}

		identity := string(uuid[:n])

		if !strings.HasPrefix(identity, "GPU-") {
			continue
		}

		sensor := ipc.GPUSensors{
			Source:     "NVML",
			UUID:       identity,
			MeasuredAt: time.Now().UTC().Format(time.RFC3339Nano),
		}

		// Query optional unsigned integer sensors.
		read := func(
			name string,
			extra ...uintptr,
		) *uint32 {

			proc := dll.NewProc(name)

			if proc.Find() != nil {
				return nil
			}

			var value uint32

			var rc uintptr

			switch len(extra) {

			case 0:

				rc, _, _ = proc.Call(
					device,
					uintptr(unsafe.Pointer(&value)),
				)

			case 1:

				rc, _, _ = proc.Call(
					device,
					extra[0],
					uintptr(unsafe.Pointer(&value)),
				)

			default:

				return nil
			}

			if rc != 0 {
				return nil
			}

			return &value
		}

		if value := read(
			"nvmlDeviceGetTemperature", 0,
		); value != nil && *value <= 150 {

			sensor.TemperatureC =
				sensorPtr(float64(*value))
		}

		if value := read(
			"nvmlDeviceGetPowerUsage",
		); value != nil {

			sensor.PowerW =
				sensorPtr(float64(*value) / 1000)
		}

		if value := read(
			"nvmlDeviceGetClockInfo", 0,
		); value != nil {

			sensor.CoreClockMHz =
				sensorPtr(uint64(*value))
		}

		if value := read(
			"nvmlDeviceGetClockInfo", 2,
		); value != nil {

			sensor.MemoryClockMHz =
				sensorPtr(uint64(*value))
		}

		if value := read(
			"nvmlDeviceGetFanSpeed",
		); value != nil && *value <= 100 {

			sensor.FanPct =
				sensorPtr(float64(*value))
		}

		utilization := dll.NewProc(
			"nvmlDeviceGetUtilizationRates",
		)

		if utilization.Find() == nil {

			var values struct {
				GPU    uint32
				Memory uint32
			}

			rc, _, _ = utilization.Call(
				device,
				uintptr(unsafe.Pointer(&values)),
			)

			if rc == 0 {

				if values.GPU <= 100 {
					sensor.UtilizationPct =
						sensorPtr(float64(values.GPU))
				}

				if values.Memory <= 100 {
					sensor.MemoryUtilizationPct =
						sensorPtr(float64(values.Memory))
				}
			}
		}

		memory := dll.NewProc("nvmlDeviceGetMemoryInfo")

		if memory.Find() == nil {

			var values struct {
				Total uint64
				Free  uint64
				Used  uint64
			}

			rc, _, _ = memory.Call(
				device,
				uintptr(unsafe.Pointer(&values)),
			)

			if rc == 0 &&
				values.Total > 0 &&
				values.Used <= values.Total {

				sensor.MemoryTotalMB =
					sensorPtr(values.Total / 1048576)

				sensor.MemoryUsedMB =
					sensorPtr(values.Used / 1048576)
			}
		}

		result = append(result, sensor)
	}

	return result
}

// Internal probe mode exits before enrollment,
// IPC startup or inference initialization.
func init() {

	if len(os.Args) != 2 ||
		os.Args[1] != "--internal-live-nvml-probe" {

		return
	}

	if err := json.NewEncoder(os.Stdout).Encode(
		collectNVMLSensors(),
	); err != nil {

		os.Exit(1)
	}

	os.Exit(0)
}

func runGPUSensorLoop(
	ctx context.Context,
	cache *liveSensorCache,
) {
	go superviseGPUProvider(ctx, cache, "nvidia")
	superviseGPUProvider(ctx, cache, "amd")
}
