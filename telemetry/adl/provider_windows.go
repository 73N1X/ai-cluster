//go:build windows && amd64

package adl

import (
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type nativeAdapter struct {
	Size           int32
	Index          int32
	UDID           [256]byte
	Bus            int32
	Device         int32
	Function       int32
	Vendor         int32
	Name           [256]byte
	DisplayName    [256]byte
	Present        int32
	Exist          int32
	DriverPath     [256]byte
	DriverPathExt  [256]byte
	PNPString      [256]byte
	OSDisplayIndex int32
}

type nativePMLog struct {
	Size    int32
	Sensors [256]SensorPair
}

var (
	_ [1572 - int(unsafe.Sizeof(nativeAdapter{}))]byte
	_ [int(unsafe.Sizeof(nativeAdapter{})) - 1572]byte

	_ [2052 - int(unsafe.Sizeof(nativePMLog{}))]byte
	_ [int(unsafe.Sizeof(nativePMLog{})) - 2052]byte

	_ [264 - int(unsafe.Offsetof(nativeAdapter{}.Bus))]byte
	_ [int(unsafe.Offsetof(nativeAdapter{}.Bus)) - 264]byte

	_ [280 - int(unsafe.Offsetof(nativeAdapter{}.Name))]byte
	_ [int(unsafe.Offsetof(nativeAdapter{}.Name)) - 280]byte

	_ [4 - int(unsafe.Offsetof(nativePMLog{}.Sensors))]byte
	_ [int(unsafe.Offsetof(nativePMLog{}.Sensors)) - 4]byte
)

type Provider struct {
	context uintptr

	destroy *windows.LazyProc
	count   *windows.LazyProc
	info    *windows.LazyProc
	query   *windows.LazyProc

	adapters []Adapter
	groups   []AdapterGroup
}

var (
	adlCRT    = windows.NewLazySystemDLL("msvcrt.dll")
	adlMalloc = adlCRT.NewProc("malloc")
)

// ADL must receive native memory, not Go-managed memory.
func allocateNative(size uintptr) uintptr {
	n := int32(size)

	if n <= 0 || n > 64*1024*1024 {
		return 0
	}

	result, _, _ := adlMalloc.Call(uintptr(n))

	return result
}

var allocateCallback = syscall.NewCallbackCDecl(
	allocateNative,
)

func Open() (*Provider, error) {
	dll := windows.NewLazySystemDLL("atiadlxx.dll")

	if err := dll.Load(); err != nil {
		return nil, fmt.Errorf("ADL DLL: %w", err)
	}

	if err := adlMalloc.Find(); err != nil {
		return nil, fmt.Errorf("ADL allocator: %w", err)
	}

	create := dll.NewProc("ADL2_Main_Control_Create")

	p := &Provider{
		destroy: dll.NewProc("ADL2_Main_Control_Destroy"),
		count:   dll.NewProc("ADL2_Adapter_NumberOfAdapters_Get"),
		info:    dll.NewProc("ADL2_Adapter_AdapterInfo_Get"),
		query:   dll.NewProc("ADL2_New_QueryPMLogData_Get"),
	}

	for _, proc := range []*windows.LazyProc{
		create, p.destroy, p.count, p.info, p.query,
	} {
		if err := proc.Find(); err != nil {
			return nil, fmt.Errorf("ADL export: %w", err)
		}
	}

	var context uintptr

	var pin runtime.Pinner

	pin.Pin(&context)
	defer pin.Unpin()

	rc, _, _ := create.Call(
		allocateCallback,
		1,
		uintptr(unsafe.Pointer(&context)),
	)

	if int32(rc) != 0 || context == 0 {
		return nil, fmt.Errorf(
			"ADL create: rc=%d",
			int32(rc),
		)
	}

	p.context = context

	if err := p.enumerate(); err != nil {
		p.Close()
		return nil, err
	}

	return p, nil
}

func (p *Provider) Close() {
	if p != nil && p.context != 0 {
		p.destroy.Call(p.context)
		p.context = 0
	}
}

func (p *Provider) enumerate() error {

	var count int32

	var pin runtime.Pinner

	pin.Pin(&count)
	defer pin.Unpin()

	rc, _, _ := p.count.Call(
		p.context,
		uintptr(unsafe.Pointer(&count)),
	)

	if int32(rc) != 0 || count <= 0 || count > 256 {
		return fmt.Errorf(
			"ADL adapter count: rc=%d count=%d",
			int32(rc), count,
		)
	}

	native := make([]nativeAdapter, int(count))

	for i := range native {
		native[i].Size = int32(
			unsafe.Sizeof(nativeAdapter{}),
		)
	}

	pin.Pin(&native[0])

	rc, _, _ = p.info.Call(
		p.context,
		uintptr(unsafe.Pointer(&native[0])),
		uintptr(len(native))*unsafe.Sizeof(nativeAdapter{}),
	)

	runtime.KeepAlive(native)

	if int32(rc) != 0 {
		return fmt.Errorf(
			"ADL adapter info: rc=%d",
			int32(rc),
		)
	}

	for _, a := range native {

		name, _, _ := strings.Cut(
			string(a.Name[:]), "\x00",
		)

		p.adapters = append(p.adapters, Adapter{
			Index:    a.Index,
			Vendor:   a.Vendor,
			Bus:      a.Bus,
			Device:   a.Device,
			Function: a.Function,
			Name:     name,
			Present:  a.Present == 1,
			Exists:   a.Exist == 1,
		})
	}

	p.groups = GroupAdapters(p.adapters)

	if len(p.groups) == 0 {
		return fmt.Errorf("ADL: no eligible adapters")
	}

	return nil
}

func (p *Provider) Adapters() []Adapter {
	return append([]Adapter(nil), p.adapters...)
}

func (p *Provider) Groups() []AdapterGroup {
	result := make([]AdapterGroup, 0, len(p.groups))

	for _, group := range p.groups {
		group.Indices = append([]int32(nil), group.Indices...)
		result = append(result, group)
	}

	return result
}

func (p *Provider) Sample() []Snapshot {

	result := make([]Snapshot, 0)

	if p == nil || p.context == 0 {
		return result
	}

	for _, group := range p.groups {

		for _, index := range group.Indices {

			var data nativePMLog

			data.Size = int32(unsafe.Sizeof(data))

			rc := func() uintptr {

				var pin runtime.Pinner

				pin.Pin(&data)
				defer pin.Unpin()

				rc, _, _ := p.query.Call(
					p.context,
					uintptr(index),
					uintptr(unsafe.Pointer(&data)),
				)

				return rc
			}()

			if int32(rc) != 0 ||
				data.Size != int32(unsafe.Sizeof(data)) {
				continue
			}

			sample := Normalize(
				group,
				index,
				data.Sensors[:],
				time.Now(),
			)

			if len(sample.Readings) == 0 {
				continue
			}

			result = append(result, sample)

			// One successful sample per PCI group.
			break
		}
	}

	return result
}
