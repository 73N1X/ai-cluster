//go:build windows && amd64

package main

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"unsafe"
)

const (
	adlxGPU2QueryInterfaceSlot = 2
	adlxGPU2LUIDSlot           = 34
)

// ABI verified against the official AMD ADLX SDK.
// Windows LUID is an adapter identifier, not a node mask.
type adlxAdapterLUIDRaw struct {
	LowPart  uint32
	HighPart int32
}

// Compile-time ABI assertions.
var (
	_ [8 - int(unsafe.Sizeof(adlxAdapterLUIDRaw{}))]byte
	_ [int(unsafe.Sizeof(adlxAdapterLUIDRaw{})) - 8]byte

	_ [4 - int(unsafe.Alignof(adlxAdapterLUIDRaw{}))]byte
	_ [int(unsafe.Alignof(adlxAdapterLUIDRaw{})) - 4]byte

	_ [0 - int(unsafe.Offsetof(adlxAdapterLUIDRaw{}.LowPart))]byte

	_ [4 - int(unsafe.Offsetof(adlxAdapterLUIDRaw{}.HighPart))]byte
	_ [int(unsafe.Offsetof(adlxAdapterLUIDRaw{}.HighPart)) - 4]byte
)

type adlxAdapterIdentityResult struct {
	Index       uint64 `json:"index"`
	PCIBusID    string `json:"pci_bus_id,omitempty"`
	AdapterLUID string `json:"adapter_luid,omitempty"`
	LUIDValid   bool   `json:"luid_valid"`
	QueryResult int32  `json:"query_interface_result"`
	LUIDResult  *int32 `json:"luid_result,omitempty"`
}

func adlxReadAdapterLUID(
	gpu uintptr,
) (string, int32, *int32) {

	if gpu == 0 {
		return "", -1, nil
	}

	// ADLX uses a UTF-16 interface identifier,
	// not a COM GUID.
	iid := [...]uint16{
		'I', 'A', 'D', 'L', 'X',
		'G', 'P', 'U', '2', 0,
	}

	var pin runtime.Pinner
	pin.Pin(&iid[0])
	defer pin.Unpin()

	var gpu2 uintptr

	queryRC := int32(adlxObjectOutput(
		gpu,
		adlxGPU2QueryInterfaceSlot,
		uintptr(unsafe.Pointer(&iid[0])),
		unsafe.Pointer(&gpu2),
	))

	runtime.KeepAlive(&iid)

	if queryRC != 0 || gpu2 == 0 {
		return "", queryRC, nil
	}

	defer adlxRelease(gpu2)

	var raw adlxAdapterLUIDRaw

	luidRC := int32(adlxOutput(
		gpu2,
		adlxGPU2LUIDSlot,
		unsafe.Pointer(&raw),
	))

	runtime.KeepAlive(&raw)

	if luidRC != 0 {
		return "", queryRC, &luidRC
	}

	if raw.LowPart == 0 && raw.HighPart == 0 {
		return "", queryRC, &luidRC
	}

	// Preserve the native eight-byte Windows LUID.
	// Match the raw-byte hexadecimal format used
	// by the CUDA and Vulkan identity providers.
	var bytes [8]byte

	binary.LittleEndian.PutUint32(
		bytes[0:4], raw.LowPart,
	)

	binary.LittleEndian.PutUint32(
		bytes[4:8], uint32(raw.HighPart),
	)

	return hex.EncodeToString(bytes[:]),
		queryRC,
		&luidRC
}

func runADLXIdentityProbe() int {

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	provider := openADLXProvider()

	if provider == nil {
		fmt.Fprintln(
			os.Stderr,
			"ADLX initialization unavailable",
		)
		return 2
	}

	defer provider.close()

	var list uintptr

	rc := adlxOutput(
		provider.system,
		adlxSystem_GetGPUs,
		unsafe.Pointer(&list),
	)

	if !adlxOK(rc) || list == 0 {
		fmt.Fprintf(
			os.Stderr,
			"ADLX GetGPUs failed: %d\n",
			int32(rc),
		)
		return 3
	}

	defer adlxRelease(list)

	begin := adlxCall(
		list, adlxGPUList_Begin,
	)

	end := adlxCall(
		list, adlxGPUList_End,
	)

	if begin == ^uintptr(0) ||
		end == ^uintptr(0) ||
		end < begin ||
		end-begin > 64 {

		fmt.Fprintln(
			os.Stderr,
			"Invalid ADLX GPU list",
		)

		return 4
	}

	records := make(
		[]adlxAdapterIdentityResult,
		0,
	)

	for index := begin; index < end; index++ {

		var gpu uintptr

		rc := adlxObjectOutput(
			list,
			adlxGPUList_At_GPUList,
			index,
			unsafe.Pointer(&gpu),
		)

		if !adlxOK(rc) || gpu == 0 {
			fmt.Fprintf(
				os.Stderr,
				"ADLX GPU %d unavailable: %d\n",
				index,
				int32(rc),
			)

			continue
		}

		record := func() adlxAdapterIdentityResult {

			defer adlxRelease(gpu)

			luid, queryRC, luidRC :=
				adlxReadAdapterLUID(gpu)

			return adlxAdapterIdentityResult{
				Index:       uint64(index),
				PCIBusID:    provider.pciIdentity(gpu),
				AdapterLUID: luid,
				LUIDValid:   luid != "",
				QueryResult: queryRC,
				LUIDResult:  luidRC,
			}
		}()

		records = append(records, record)
	}

	result := struct {
		Provider         string                      `json:"provider"`
		MappingAvailable bool                        `json:"mapping_available"`
		GPUCount         uint64                      `json:"gpu_count"`
		Devices          []adlxAdapterIdentityResult `json:"devices"`
	}{
		Provider:         "ADLX",
		MappingAvailable: provider.mapping != 0,
		GPUCount:         uint64(end - begin),
		Devices:          records,
	}

	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")

	if err := encoder.Encode(result); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 5
	}

	if len(records) == 0 {
		return 6
	}

	return 0
}

// Internal diagnostics only. No enrollment, IPC,
// Master connection or inference initialization.
func init() {

	if len(os.Args) == 2 &&
		os.Args[1] == "--internal-adlx-identity-probe" {

		os.Exit(runADLXIdentityProbe())
	}
}
