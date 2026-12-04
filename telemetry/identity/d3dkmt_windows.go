//go:build windows && amd64

package identity

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	kmtAdapterAddress       = 6
	kmtPhysicalAdapterCount = 30
)

type kmtOpenAdapter struct {
	LowPart  uint32
	HighPart int32
	Handle   uint32
}

type kmtQueryAdapter struct {
	Handle   uint32
	Type     uint32
	Data     uintptr
	DataSize uint32
}

type kmtCloseAdapter struct {
	Handle uint32
}

type kmtAddress struct {
	Bus      uint32
	Device   uint32
	Function uint32
}

// Bidirectional compile-time size assertions.
var (
	_ [12 - int(unsafe.Sizeof(kmtOpenAdapter{}))]byte
	_ [int(unsafe.Sizeof(kmtOpenAdapter{})) - 12]byte

	_ [24 - int(unsafe.Sizeof(kmtQueryAdapter{}))]byte
	_ [int(unsafe.Sizeof(kmtQueryAdapter{})) - 24]byte

	_ [4 - int(unsafe.Sizeof(kmtCloseAdapter{}))]byte
	_ [int(unsafe.Sizeof(kmtCloseAdapter{})) - 4]byte

	_ [12 - int(unsafe.Sizeof(kmtAddress{}))]byte
	_ [int(unsafe.Sizeof(kmtAddress{})) - 12]byte

	_ [8 - int(unsafe.Offsetof(kmtQueryAdapter{}.Data))]byte
	_ [int(unsafe.Offsetof(kmtQueryAdapter{}.Data)) - 8]byte

	_ [16 - int(unsafe.Offsetof(kmtQueryAdapter{}.DataSize))]byte
	_ [int(unsafe.Offsetof(kmtQueryAdapter{}.DataSize)) - 16]byte
)

var (
	kmtDLL = windows.NewLazySystemDLL("gdi32.dll")

	kmtOpen = kmtDLL.NewProc(
		"D3DKMTOpenAdapterFromLuid",
	)

	kmtQuery = kmtDLL.NewProc(
		"D3DKMTQueryAdapterInfo",
	)

	kmtClose = kmtDLL.NewProc(
		"D3DKMTCloseAdapter",
	)
)

func kmtQueryNative(
	handle uint32,
	kind uint32,
	output unsafe.Pointer,
	size uint32,
) error {

	if output == nil || size == 0 {
		return fmt.Errorf("invalid native output")
	}

	var pin runtime.Pinner

	pin.Pin(output)
	defer pin.Unpin()

	request := kmtQueryAdapter{
		Handle:   handle,
		Type:     kind,
		Data:     uintptr(output),
		DataSize: size,
	}

	pin.Pin(&request)

	rc, _, _ := kmtQuery.Call(
		uintptr(unsafe.Pointer(&request)),
	)

	runtime.KeepAlive(output)

	if uint32(rc) != 0 {
		return fmt.Errorf(
			"D3DKMT query type=%d status=0x%08x",
			kind, uint32(rc),
		)
	}

	return nil
}

func ResolveWindowsBDF(
	luid string,
) (result Bridge, err error) {

	raw, err := ParseLUID(luid)

	if err != nil {
		return result, err
	}

	for _, proc := range []*windows.LazyProc{
		kmtOpen, kmtQuery, kmtClose,
	} {

		if err := proc.Find(); err != nil {
			return result, err
		}
	}

	adapter := kmtOpenAdapter{
		LowPart: binary.LittleEndian.Uint32(raw[:4]),
		HighPart: int32(
			binary.LittleEndian.Uint32(raw[4:]),
		),
	}

	var pin runtime.Pinner
	pin.Pin(&adapter)
	defer pin.Unpin()

	rc, _, _ := kmtOpen.Call(
		uintptr(unsafe.Pointer(&adapter)),
	)

	if uint32(rc) != 0 || adapter.Handle == 0 {

		return result, fmt.Errorf(
			"D3DKMT open status=0x%08x handle=%d",
			uint32(rc), adapter.Handle,
		)
	}

	defer func() {

		request := kmtCloseAdapter{
			Handle: adapter.Handle,
		}

		var closePin runtime.Pinner
		closePin.Pin(&request)
		defer closePin.Unpin()

		rc, _, _ := kmtClose.Call(
			uintptr(unsafe.Pointer(&request)),
		)

		if uint32(rc) != 0 && err == nil {

			result = Bridge{}

			err = fmt.Errorf(
				"D3DKMT close status=0x%08x",
				uint32(rc),
			)
		}
	}()

	var count uint32

	if err := kmtQueryNative(
		adapter.Handle,
		kmtPhysicalAdapterCount,
		unsafe.Pointer(&count),
		uint32(unsafe.Sizeof(count)),
	); err != nil {

		return result, err
	}

	if count != 1 {

		return result, fmt.Errorf(
			"ambiguous physical adapter count: %d",
			count,
		)
	}

	address := kmtAddress{
		Bus:      ^uint32(0),
		Device:   ^uint32(0),
		Function: ^uint32(0),
	}

	if err := kmtQueryNative(
		adapter.Handle,
		kmtAdapterAddress,
		unsafe.Pointer(&address),
		uint32(unsafe.Sizeof(address)),
	); err != nil {

		return result, err
	}

	bdf, err := FormatBDF(
		address.Bus,
		address.Device,
		address.Function,
	)

	if err != nil {
		return result, err
	}

	return Bridge{
		LUID:          CanonicalLUID(luid),
		BDF:           bdf,
		PhysicalCount: count,
		Source:        "D3DKMT",
	}, nil
}
