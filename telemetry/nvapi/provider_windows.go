//go:build windows && amd64

package nvapi

import (
	"ai-cluster/ipc"
	"ai-cluster/telemetry/identity"

	"encoding/hex"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type Provider struct {
	query *windows.LazyProc

	unload      uintptr
	enumerate   uintptr
	logical     uintptr
	logicalInfo uintptr
	adapterID   uintptr

	utilization uintptr
	clocks      uintptr
	thermal     uintptr
	tach        uintptr
	pstate      uintptr
	width       uintptr

	initialized bool
}

func statusOK(value uintptr) bool {
	return int32(value) == 0
}

func (p *Provider) resolve(id uint32) uintptr {
	address, _, _ := p.query.Call(uintptr(id))
	return address
}

func outputCall(
	address uintptr,
	handle uintptr,
	output unsafe.Pointer,
) bool {

	if address == 0 || handle == 0 || output == nil {
		return false
	}

	var pin runtime.Pinner

	pin.Pin(output)
	defer pin.Unpin()

	result, _, _ := syscall.SyscallN(
		address,
		handle,
		uintptr(output),
	)

	runtime.KeepAlive(output)

	return statusOK(result)
}

func Open() (*Provider, error) {

	dll := windows.NewLazySystemDLL("nvapi64.dll")

	if err := dll.Load(); err != nil {
		return nil, err
	}

	query := dll.NewProc("nvapi_QueryInterface")

	if err := query.Find(); err != nil {
		return nil, err
	}

	p := &Provider{query: query}

	initialize := p.resolve(idInitialize)

	p.unload = p.resolve(idUnload)

	if initialize == 0 || p.unload == 0 {
		return nil, fmt.Errorf("NVAPI initialization unavailable")
	}

	rc, _, _ := syscall.SyscallN(initialize)

	if !statusOK(rc) {
		return nil, fmt.Errorf(
			"NvAPI_Initialize: %d",
			int32(rc),
		)
	}

	p.initialized = true

	p.enumerate = p.resolve(idEnumerate)
	p.logical = p.resolve(idLogical)
	p.logicalInfo = p.resolve(idLogicalInfo)
	p.adapterID = p.resolve(idAdapterID)

	if p.enumerate == 0 ||
		p.logical == 0 ||
		p.logicalInfo == 0 {

		p.Close()

		return nil, fmt.Errorf(
			"Required NVAPI identity functions unavailable",
		)
	}

	p.utilization = p.resolve(idUtilization)
	p.clocks = p.resolve(idClocks)
	p.thermal = p.resolve(idThermal)
	p.tach = p.resolve(idTach)
	p.pstate = p.resolve(idPstate)
	p.width = p.resolve(idWidth)

	return p, nil
}

func (p *Provider) Close() {

	if p == nil || !p.initialized {
		return
	}

	_, _, _ = syscall.SyscallN(p.unload)

	p.initialized = false
}

func (p *Provider) handles() ([]uintptr, error) {

	var handles [64]uintptr
	var count uint32

	var pin runtime.Pinner

	pin.Pin(&handles[0])
	pin.Pin(&count)

	defer pin.Unpin()

	rc, _, _ := syscall.SyscallN(
		p.enumerate,
		uintptr(unsafe.Pointer(&handles[0])),
		uintptr(unsafe.Pointer(&count)),
	)

	if !statusOK(rc) || count > 64 {
		return nil, fmt.Errorf(
			"NVAPI enumeration failed: %d",
			int32(rc),
		)
	}

	seen := make(map[uintptr]bool)

	for _, handle := range handles[:count] {

		if handle == 0 || seen[handle] {
			return nil, fmt.Errorf(
				"Invalid physical GPU enumeration",
			)
		}

		seen[handle] = true
	}

	return append(
		[]uintptr(nil),
		handles[:count]...,
	), nil
}

func (p *Provider) adapterLUID(
	handle uintptr,
) string {

	var logical uintptr

	if !outputCall(
		p.logical,
		handle,
		unsafe.Pointer(&logical),
	) || logical == 0 {

		return ""
	}

	var luid [8]byte

	data := logicalGPUData{
		Version: version(
			unsafe.Sizeof(logicalGPUData{}), 1,
		),
	}

	var pin runtime.Pinner

	pin.Pin(&luid[0])
	pin.Pin(&data)

	defer pin.Unpin()

	data.AdapterID = uintptr(
		unsafe.Pointer(&luid[0]),
	)

	rc, _, _ := syscall.SyscallN(
		p.logicalInfo,
		logical,
		uintptr(unsafe.Pointer(&data)),
	)

	runtime.KeepAlive(&data)
	runtime.KeepAlive(&luid)

	if !statusOK(rc) ||
		data.PhysicalCount != 1 ||
		data.Handles[0] != handle {

		return ""
	}

	canonical := identity.CanonicalLUID(
		hex.EncodeToString(luid[:]),
	)

	if canonical == "" {
		return ""
	}

	// Independently corroborate the LUID when
	// the direct adapter identity API is supported.
	if p.adapterID != 0 {

		var direct [8]byte

		if outputCall(
			p.adapterID,
			handle,
			unsafe.Pointer(&direct[0]),
		) {

			if direct != luid {
				return ""
			}
		}
	}

	return canonical
}

func scalar(
	address uintptr,
	handle uintptr,
) (uint32, bool) {

	var value uint32

	ok := outputCall(
		address,
		handle,
		unsafe.Pointer(&value),
	)

	return value, ok
}

func (p *Provider) Sample() []ipc.GPUSensors {

	if p == nil || !p.initialized {
		return nil
	}

	handles, err := p.handles()

	if err != nil {
		return nil
	}

	identities := make(map[uintptr]string)
	seen := make(map[string]bool)

	for _, handle := range handles {

		luid := p.adapterLUID(handle)

		if luid == "" || seen[luid] {
			return nil
		}

		seen[luid] = true
		identities[handle] = luid
	}

	result := make(
		[]ipc.GPUSensors,
		0,
		len(handles),
	)

	for _, handle := range handles {

		luid := identities[handle]

		sample := p.sampleGPU(handle, luid)

		if p.adapterLUID(handle) != luid {
			return nil
		}

		if len(sample.Additional) > 0 {
			result = append(result, sample)
		}
	}

	current, err := p.handles()

	if err != nil || len(current) != len(handles) {
		return nil
	}

	for _, handle := range current {

		luid, exists := identities[handle]

		if !exists ||
			p.adapterLUID(handle) != luid {

			return nil
		}
	}

	return result
}
