//go:build windows && amd64

package igcl

import (
	"ai-cluster/ipc"
	"ai-cluster/telemetry/identity"

	"encoding/binary"
	"encoding/hex"
	"fmt"
	"reflect"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type adapter struct {
	Handle   uintptr
	LUID     string
	DeviceID uint32
}

type history struct {
	Adapter     adapter
	Frame       counterFrame
	CollectedAt time.Time
}

type Provider struct {
	handle uintptr

	closeProc  *windows.LazyProc
	enumerate  *windows.LazyProc
	properties *windows.LazyProc
	telemetry  *windows.LazyProc

	previous map[string]history
}

func buffer(size int) []uint64 {

	return make(
		[]uint64,
		(size+7)/8,
	)
}

func bytesOf(words []uint64, size int) []byte {

	return unsafe.Slice(
		(*byte)(unsafe.Pointer(&words[0])),
		size,
	)
}

func Open() (*Provider, error) {

	dll := windows.NewLazySystemDLL("ControlLib.dll")

	if err := dll.Load(); err != nil {
		return nil, err
	}

	initialize := dll.NewProc("ctlInit")

	p := &Provider{
		closeProc:  dll.NewProc("ctlClose"),
		enumerate:  dll.NewProc("ctlEnumerateDevices"),
		properties: dll.NewProc("ctlGetDeviceProperties"),
		telemetry:  dll.NewProc("ctlPowerTelemetryGet"),
		previous:   make(map[string]history),
	}

	for _, proc := range []*windows.LazyProc{
		initialize,
		p.closeProc,
		p.enumerate,
		p.properties,
		p.telemetry,
	} {

		if err := proc.Find(); err != nil {
			return nil, err
		}
	}

	words := buffer(abiInitSize)

	raw := bytesOf(words, abiInitSize)

	binary.LittleEndian.PutUint32(
		raw[offInitSize:],
		abiInitSize,
	)

	raw[offInitVersion] = 0

	binary.LittleEndian.PutUint32(
		raw[offInitAppVersion:],
		abiAppVersion,
	)

	binary.LittleEndian.PutUint32(
		raw[offInitFlags:],
		abiLevelZero,
	)

	var handle uintptr

	var pin runtime.Pinner

	pin.Pin(&words[0])
	pin.Pin(&handle)

	defer pin.Unpin()

	rc, _, _ := initialize.Call(
		uintptr(unsafe.Pointer(&words[0])),
		uintptr(unsafe.Pointer(&handle)),
	)

	runtime.KeepAlive(words)

	if uint32(rc) != abiSuccess || handle == 0 {

		return nil, fmt.Errorf(
			"ctlInit failed: 0x%08x",
			uint32(rc),
		)
	}

	p.handle = handle

	return p, nil
}

func (p *Provider) Close() {

	if p == nil || p.handle == 0 {
		return
	}

	p.closeProc.Call(p.handle)

	p.handle = 0
	p.previous = nil
}

func (p *Provider) identify(
	handle uintptr,
) (adapter, bool, error) {

	var result adapter

	words := buffer(abiPropertiesSize)
	raw := bytesOf(words, abiPropertiesSize)

	var luid uint64

	var pin runtime.Pinner

	pin.Pin(&words[0])
	pin.Pin(&luid)

	defer pin.Unpin()

	binary.LittleEndian.PutUint32(
		raw[offPropertiesSize:],
		abiPropertiesSize,
	)

	raw[offPropertiesVersion] = 0

	binary.LittleEndian.PutUint64(
		raw[offPropertiesID:],
		uint64(uintptr(unsafe.Pointer(&luid))),
	)

	binary.LittleEndian.PutUint32(
		raw[offPropertiesIDSize:],
		abiLUIDSize,
	)

	rc, _, _ := p.properties.Call(
		handle,
		uintptr(unsafe.Pointer(&words[0])),
	)

	runtime.KeepAlive(words)
	runtime.KeepAlive(&luid)

	if uint32(rc) != abiSuccess {

		return result, false, fmt.Errorf(
			"ctlGetDeviceProperties failed: 0x%08x",
			uint32(rc),
		)
	}

	if binary.LittleEndian.Uint32(
		raw[offPropertiesType:],
	) != abiGraphicsDevice {

		return result, false, nil
	}

	vendor := binary.LittleEndian.Uint32(
		raw[offPropertiesVendor:],
	)

	device := binary.LittleEndian.Uint32(
		raw[offPropertiesDevice:],
	)

	flags := binary.LittleEndian.Uint32(
		raw[offPropertiesFlags:],
	)

	if vendor != 0x8086 ||
		device == 0 ||
		flags&(abiLinkedPrimary|abiLinkedSecondary) != 0 ||
		binary.LittleEndian.Uint32(
			raw[offPropertiesIDSize:],
		) != abiLUIDSize {

		return result, false, fmt.Errorf(
			"unvalidated Intel graphics identity",
		)
	}

	var id [8]byte

	binary.LittleEndian.PutUint64(
		id[:],
		luid,
	)

	canonical := identity.CanonicalLUID(
		hex.EncodeToString(id[:]),
	)

	if canonical == "" {

		return result, false, fmt.Errorf(
			"invalid Intel adapter LUID",
		)
	}

	return adapter{
		Handle:   handle,
		LUID:     canonical,
		DeviceID: device,
	}, true, nil
}

func (p *Provider) inventory() (
	map[string]adapter,
	error,
) {

	var count uint32

	var pin runtime.Pinner

	pin.Pin(&count)

	defer pin.Unpin()

	rc, _, _ := p.enumerate.Call(
		p.handle,
		uintptr(unsafe.Pointer(&count)),
		0,
	)

	if uint32(rc) != abiSuccess ||
		count == 0 ||
		count > 64 {

		return nil, fmt.Errorf(
			"Intel enumeration failed",
		)
	}

	capacity := count
	handles := make([]uintptr, capacity)

	pin.Pin(&handles[0])

	rc, _, _ = p.enumerate.Call(
		p.handle,
		uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&handles[0])),
	)

	if uint32(rc) != abiSuccess ||
		count != capacity {

		return nil, fmt.Errorf(
			"Intel inventory changed",
		)
	}

	result := make(map[string]adapter)
	seen := make(map[uintptr]bool)

	for _, handle := range handles[:count] {

		if handle == 0 || seen[handle] {

			return nil, fmt.Errorf(
				"invalid Intel device handle",
			)
		}

		seen[handle] = true

		device, graphics, err := p.identify(handle)

		if err != nil {
			return nil, err
		}

		if !graphics {
			continue
		}

		if _, exists := result[device.LUID]; exists {

			return nil, fmt.Errorf(
				"duplicate Intel adapter LUID",
			)
		}

		result[device.LUID] = device
	}

	return result, nil
}

func (p *Provider) Sample() ([]Record, error) {

	if p == nil || p.handle == 0 {

		return nil, fmt.Errorf(
			"Intel provider unavailable",
		)
	}

	before, err := p.inventory()

	if err != nil {
		p.previous = make(map[string]history)
		return nil, err
	}

	// Restrict the experimental implementation until
	// multi-adapter telemetry is verified on hardware.
	if len(before) != 1 {

		p.previous = make(map[string]history)

		return nil, fmt.Errorf(
			"exactly one Intel graphics adapter required",
		)
	}

	next := make(map[string]history)
	var result []Record

	for luid, device := range before {

		words := buffer(abiTelemetrySize)
		raw := bytesOf(words, abiTelemetrySize)

		binary.LittleEndian.PutUint32(
			raw[offTelemetrySize:],
			abiTelemetrySize,
		)

		raw[offTelemetryVersion] = 0

		var pin runtime.Pinner

		pin.Pin(&words[0])

		rc, _, _ := p.telemetry.Call(
			device.Handle,
			uintptr(unsafe.Pointer(&words[0])),
		)

		runtime.KeepAlive(words)

		pin.Unpin()

		if uint32(rc) != abiSuccess {
			continue
		}

		now := time.Now().UTC()

		var previous *counterFrame

		if old, exists := p.previous[luid]; exists &&
			old.Adapter == device &&
			now.Sub(old.CollectedAt) > 0 &&
			now.Sub(old.CollectedAt) <= 10*time.Second {

			previous = &old.Frame
		}

		readings, counters := decodeTelemetry(
			raw,
			previous,
		)

		next[luid] = history{
			Adapter:     device,
			Frame:       counters,
			CollectedAt: now,
		}

		if len(readings) == 0 {
			continue
		}

		result = append(result, Record{
			DeviceID: device.DeviceID,
			Sensors: ipc.GPUSensors{
				Source:      "IGCL",
				AdapterLUID: luid,
				MeasuredAt:  now.Format(time.RFC3339Nano),
				Additional:  readings,
			},
		})
	}

	after, err := p.inventory()

	if err != nil ||
		!reflect.DeepEqual(before, after) {

		p.previous = make(map[string]history)

		return nil, fmt.Errorf(
			"Intel topology changed during acquisition",
		)
	}

	p.previous = next

	return result, nil
}
