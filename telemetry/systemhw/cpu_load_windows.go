//go:build windows && amd64

package systemhw

import (
	"ai-cluster/ipc"
	"fmt"
	"math"
	"math/bits"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var cpuPDH = windows.NewLazySystemDLL("pdh.dll")

var cpuPDHOpen = cpuPDH.NewProc("PdhOpenQueryW")
var cpuPDHClose = cpuPDH.NewProc("PdhCloseQuery")
var cpuPDHAdd = cpuPDH.NewProc("PdhAddEnglishCounterW")
var cpuPDHCollect = cpuPDH.NewProc("PdhCollectQueryData")
var cpuPDHFormat = cpuPDH.NewProc("PdhGetFormattedCounterValue")

var cpuAffinity = kernel.NewProc("GetProcessAffinityMask")

const pdhFormatDouble = 0x200

type pdhDoubleValue struct {
	Status  uint32
	Padding uint32
	Value   float64
}

var (
	_ [16 - int(unsafe.Sizeof(pdhDoubleValue{}))]byte
	_ [int(unsafe.Sizeof(pdhDoubleValue{})) - 16]byte
)

type cpuLoadCounter struct {
	processor uint32
	handle    uintptr
}

type CPULoadProvider struct {
	query    uintptr
	mask     uint64
	counters []cpuLoadCounter
	previous time.Time
}

func activeCPUMask(
	groups uint16,
	logical uint32,
) uint64 {

	if groups != 1 ||
		logical == 0 ||
		logical > 64 ||
		cpuAffinity.Find() != nil {

		return 0
	}

	var processMask uintptr
	var systemMask uintptr

	var pin runtime.Pinner

	pin.Pin(&processMask)
	pin.Pin(&systemMask)

	defer pin.Unpin()

	ok, _, _ := cpuAffinity.Call(
		^uintptr(0),
		uintptr(unsafe.Pointer(&processMask)),
		uintptr(unsafe.Pointer(&systemMask)),
	)

	if ok == 0 ||
		systemMask == 0 ||
		bits.OnesCount64(uint64(systemMask)) != int(logical) {

		return 0
	}

	return uint64(systemMask)
}

func (p *CPULoadProvider) Close() {

	if p.query != 0 {
		cpuPDHClose.Call(p.query)
	}

	p.query = 0
	p.mask = 0
	p.counters = nil
	p.previous = time.Time{}
}

func (p *CPULoadProvider) open(mask uint64) bool {

	p.Close()

	for _, proc := range []*windows.LazyProc{
		cpuPDHOpen,
		cpuPDHClose,
		cpuPDHAdd,
		cpuPDHCollect,
		cpuPDHFormat,
	} {

		if proc.Find() != nil {
			return false
		}
	}

	var query uintptr

	var pin runtime.Pinner

	pin.Pin(&query)

	rc, _, _ := cpuPDHOpen.Call(
		0,
		0,
		uintptr(unsafe.Pointer(&query)),
	)

	pin.Unpin()

	if uint32(rc) != 0 || query == 0 {
		return false
	}

	p.query = query
	p.mask = mask

	for number := uint32(0); number < 64; number++ {

		if mask&(uint64(1)<<number) == 0 {
			continue
		}

		path, err := windows.UTF16PtrFromString(
			fmt.Sprintf(
				`\Processor Information(0,%d)\%% Processor Time`,
				number,
			),
		)

		if err != nil {
			continue
		}

		var handle uintptr
		var pin runtime.Pinner

		pin.Pin(path)
		pin.Pin(&handle)

		rc, _, _ := cpuPDHAdd.Call(
			p.query,
			uintptr(unsafe.Pointer(path)),
			0,
			uintptr(unsafe.Pointer(&handle)),
		)

		runtime.KeepAlive(path)
		pin.Unpin()

		if uint32(rc) != 0 || handle == 0 {
			continue
		}

		p.counters = append(
			p.counters,
			cpuLoadCounter{
				processor: number,
				handle:    handle,
			},
		)
	}

	if len(p.counters) == 0 {
		p.Close()
		return false
	}

	return true
}

func (p *CPULoadProvider) Sample(
	snapshot *ipc.CPUHardwareSnapshot,
) {

	if snapshot == nil {
		p.Close()
		return
	}

	mask := activeCPUMask(
		snapshot.ProcessorGroups,
		snapshot.LogicalProcessors,
	)

	if mask == 0 {
		p.Close()
		return
	}

	now := time.Now()

	if p.query == 0 ||
		p.mask != mask ||
		(!p.previous.IsZero() && now.Sub(p.previous) > 10*time.Second) {

		if !p.open(mask) {
			return
		}
	}

	rc, _, _ := cpuPDHCollect.Call(
		p.query,
	)

	if uint32(rc) != 0 {
		p.Close()
		return
	}

	previous := p.previous
	p.previous = time.Now()

	// Rate-based counters require two samples.
	if previous.IsZero() {
		return
	}

	var loads []ipc.CPULogicalLoad

	for _, counter := range p.counters {

		var value pdhDoubleValue
		var pin runtime.Pinner

		pin.Pin(&value)

		rc, _, _ := cpuPDHFormat.Call(
			counter.handle,
			pdhFormatDouble,
			0,
			uintptr(unsafe.Pointer(&value)),
		)

		pin.Unpin()

		if uint32(rc) != 0 ||
			(value.Status != 0 && value.Status != 1) ||
			math.IsNaN(value.Value) ||
			math.IsInf(value.Value, 0) ||
			value.Value < 0 ||
			value.Value > 100 {

			continue
		}

		loads = append(
			loads,
			ipc.CPULogicalLoad{
				Group:            0,
				LogicalProcessor: counter.processor,
				UtilizationPct:   value.Value,
			},
		)
	}

	if activeCPUMask(
		snapshot.ProcessorGroups,
		snapshot.LogicalProcessors,
	) != mask {

		p.Close()
		return
	}

	if len(loads) > 0 {

		snapshot.LoadSource = "PDH"

		snapshot.LoadMeasuredAt = time.Now().UTC().
			Format(time.RFC3339Nano)

		snapshot.LogicalLoads = loads
	}
}
