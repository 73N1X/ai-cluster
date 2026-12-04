package systemhw

import (
	"encoding/binary"
	"testing"
	"time"
)

func fixtureRecord(
	kind byte,
	handle uint16,
	length int,
) []byte {

	result := make([]byte, length)

	result[0] = kind
	result[1] = byte(length)

	binary.LittleEndian.PutUint16(
		result[2:],
		handle,
	)

	return result
}

func fixtureRaw(table []byte) []byte {

	result := make([]byte, 8)

	result[1] = 3
	result[2] = 6

	binary.LittleEndian.PutUint32(
		result[4:],
		uint32(len(table)),
	)

	return append(result, table...)
}

func appendFixture(
	table []byte,
	record []byte,
	values ...string,
) []byte {

	table = append(table, record...)

	for _, value := range values {

		table = append(table, []byte(value)...)
		table = append(table, 0)
	}

	if len(values) == 0 {

		table = append(table, 0)
	}

	return append(table, 0)
}

func TestSMBIOSInventory(t *testing.T) {

	var table []byte

	bios := fixtureRecord(0, 1, 9)
	bios[4] = 1
	bios[5] = 2

	table = appendFixture(
		table,
		bios,
		"FirmwareVendor",
		"F12",
	)

	board := fixtureRecord(2, 2, 8)
	board[4] = 1
	board[5] = 2

	table = appendFixture(
		table,
		board,
		"BoardVendor",
		"TestBoard",
	)

	cpu := fixtureRecord(4, 3, 0x30)

	cpu[4] = 1
	cpu[7] = 2
	cpu[0x10] = 3
	cpu[0x18] = 0x41
	cpu[0x23] = 16
	cpu[0x24] = 16
	cpu[0x25] = 24

	table = appendFixture(
		table,
		cpu,
		"CPU0",
		"TestCPU",
		"Processor",
	)

	memory := fixtureRecord(17, 4, 0x5c)

	binary.LittleEndian.PutUint16(
		memory[0x0c:],
		0x7fff,
	)

	binary.LittleEndian.PutUint32(
		memory[0x1c:],
		32768,
	)

	memory[0x0e] = 8
	memory[0x10] = 1
	memory[0x12] = 0x22
	memory[0x17] = 2

	binary.LittleEndian.PutUint16(
		memory[0x15:],
		6000,
	)

	binary.LittleEndian.PutUint16(
		memory[0x20:],
		5600,
	)

	table = appendFixture(
		table,
		memory,
		"DIMM_A2",
		"MemoryVendor",
	)

	empty := fixtureRecord(17, 5, 0x20)

	table = appendFixture(
		table,
		empty,
	)

	table = appendFixture(
		table,
		fixtureRecord(127, 0xffff, 4),
	)

	result, err := ParseRawSMBIOS(
		fixtureRaw(table),
		time.Now(),
	)

	if err != nil {

		t.Fatal(err)
	}

	if result.Firmware == nil ||
		result.Firmware.Version != "F12" {

		t.Fatal("BIOS decoding failed")
	}

	if len(result.Motherboards) != 1 ||
		result.Motherboards[0].Product != "TestBoard" {

		t.Fatal("motherboard decoding failed")
	}

	if len(result.Processors) != 1 ||
		result.Processors[0].InstalledCores != 16 ||
		result.Processors[0].InstalledThreads != 24 {

		t.Fatal("CPU decoding failed")
	}

	if len(result.MemoryModules) != 1 ||
		result.EmptyMemoryDevices != 1 {

		t.Fatal("memory inventory failed")
	}

	module := result.MemoryModules[0]

	if module.CapacityBytes == nil ||
		*module.CapacityBytes != 32*1024*1024*1024 ||
		module.MemoryType != "DDR5" ||
		module.RatedMTps != 6000 ||
		module.ConfiguredMTps != 5600 {

		t.Fatalf("invalid memory module: %+v", module)
	}
}

func TestMalformedSMBIOS(t *testing.T) {

	cases := [][]byte{
		nil,
		make([]byte, 8),
		fixtureRaw([]byte{0, 0, 0, 0}),
		fixtureRaw([]byte{0, 20, 0, 0}),
		fixtureRaw([]byte{0, 4, 0, 0, 1}),
		fixtureRaw([]byte{0, 4, 0, 0, 0, 0}),
	}

	for index, raw := range cases {

		if _, err := ParseRawSMBIOS(
			raw, time.Now(),
		); err == nil {

			t.Fatal(
				"malformed firmware accepted",
				index,
			)
		}
	}
}

func TestMemoryCapacityEncoding(t *testing.T) {

	record := firmwareRecord{
		formatted: make([]byte, 0x20),
	}

	binary.LittleEndian.PutUint16(
		record.formatted[0x0c:],
		0xffff,
	)

	value, empty := moduleCapacity(record)

	if value != nil || empty {

		t.Fatal("unknown capacity incorrectly decoded")
	}

	binary.LittleEndian.PutUint16(
		record.formatted[0x0c:],
		0x8400,
	)

	value, empty = moduleCapacity(record)

	if value == nil ||
		*value != 1024*1024 ||
		empty {

		t.Fatal("kilobyte capacity decoding failed")
	}
}
