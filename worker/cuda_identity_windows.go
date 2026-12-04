//go:build windows && amd64

package main

import (
	"ai-cluster/protocol"
	"encoding/hex"
	"regexp"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var cudaPCIBusPattern = regexp.MustCompile(
	`(?i)^[0-9a-f]{4}:[0-9a-f]{2}:[01][0-9a-f]\.[0-7]$`,
)

func populateCUDAPhysicalIdentity(
	dll *windows.LazyDLL,
	device uintptr,
	result *protocol.CUDADevice,
) {

	if dll == nil || result == nil {
		return
	}

	luidProc := dll.NewProc("cuDeviceGetLuid")

	if luidProc.Find() == nil {

		var luid [8]byte
		var nodeMask uint32

		code, _, _ := luidProc.Call(
			uintptr(unsafe.Pointer(&luid[0])),
			uintptr(unsafe.Pointer(&nodeMask)),
			device,
		)

		if int32(code) == 0 &&
			luid != ([8]byte{}) &&
			nodeMask != 0 {

			result.LUID = hex.EncodeToString(luid[:])
			result.LUIDValid = true
			result.NodeMask = nodeMask
		}
	}

	pciProc := dll.NewProc("cuDeviceGetPCIBusId")

	if pciProc.Find() == nil {

		var buffer [32]byte

		code, _, _ := pciProc.Call(
			uintptr(unsafe.Pointer(&buffer[0])),
			uintptr(len(buffer)),
			device,
		)

		if int32(code) == 0 {

			address := strings.ToLower(
				strings.TrimSpace(
					windows.ByteSliceToString(buffer[:]),
				),
			)

			if cudaPCIBusPattern.MatchString(address) {
				result.PCIBusID = address
			}
		}
	}
}
