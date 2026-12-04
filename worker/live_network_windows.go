//go:build windows

package main

import (
	"strconv"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var networkIPHelper = windows.NewLazySystemDLL("iphlpapi.dll")

var networkGetIfTable2 = networkIPHelper.NewProc("GetIfTable2")

var networkFreeMibTable = networkIPHelper.NewProc("FreeMibTable")

func sampleWindowsNetwork() (
	map[string]networkCounterSample,
	bool,
) {

	if networkGetIfTable2.Find() != nil ||
		networkFreeMibTable.Find() != nil {

		return nil, false
	}

	var table *windows.MibIfTable2

	rc, _, _ := networkGetIfTable2.Call(
		uintptr(unsafe.Pointer(&table)),
	)

	if rc != 0 || table == nil {
		return nil, false
	}

	defer networkFreeMibTable.Call(
		uintptr(unsafe.Pointer(table)),
	)

	if table.NumEntries > 4096 {
		return nil, false
	}

	rows := unsafe.Slice(
		&table.Table[0],
		int(table.NumEntries),
	)

	now := time.Now()

	result := make(
		map[string]networkCounterSample,
		len(rows),
	)

	for i := range rows {

		row := &rows[i]

		// IfOperStatusUp = 1.
		if row.OperStatus != 1 {
			continue
		}

		// IF_TYPE_SOFTWARE_LOOPBACK = 24.
		if row.Type == 24 ||
			row.InterfaceLuid == 0 {

			continue
		}

		id := strconv.FormatUint(
			row.InterfaceLuid,
			16,
		)

		// HardwareInterface is the first bit of
		// InterfaceAndOperStatusFlags.
		//
		// Count hardware Ethernet and Wi-Fi
		// adapters separately from virtual adapters.
		physical :=
			row.InterfaceAndOperStatusFlags&1 != 0 &&
				(row.Type == 6 || row.Type == 71)

		result[id] = networkCounterSample{
			ID: id,

			Name: windows.UTF16ToString(
				row.Alias[:],
			),

			Physical: physical,

			Received:    row.InOctets,
			Transmitted: row.OutOctets,

			ReceiveLinkBPS:  row.ReceiveLinkSpeed,
			TransmitLinkBPS: row.TransmitLinkSpeed,

			At: now,
		}
	}

	return result, true
}
