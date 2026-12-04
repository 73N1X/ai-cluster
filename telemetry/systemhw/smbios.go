package systemhw

import (
	"ai-cluster/ipc"

	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
	"time"
	"unicode"
)

const MaxFirmwareBytes = 16 * 1024 * 1024

type firmwareRecord struct {
	kind      byte
	handle    uint16
	formatted []byte
	strings   []string
}

func (r firmwareRecord) byteAt(offset int) byte {

	if offset < 0 || offset >= len(r.formatted) {
		return 0
	}

	return r.formatted[offset]
}

func (r firmwareRecord) wordAt(offset int) uint16 {

	if offset < 0 || offset+2 > len(r.formatted) {
		return 0
	}

	return binary.LittleEndian.Uint16(
		r.formatted[offset:],
	)
}

func (r firmwareRecord) dwordAt(offset int) uint32 {

	if offset < 0 || offset+4 > len(r.formatted) {
		return 0
	}

	return binary.LittleEndian.Uint32(
		r.formatted[offset:],
	)
}

func cleanFirmwareString(value string) string {

	value = strings.ToValidUTF8(value, "")

	value = strings.Map(func(r rune) rune {

		if unicode.IsControl(r) {
			return -1
		}

		return r

	}, value)

	value = strings.TrimSpace(value)

	if len(value) > 256 {

		value = strings.ToValidUTF8(
			value[:256], "",
		)
	}

	switch strings.ToLower(value) {

	case "", "unknown", "none", "not specified",
		"not applicable", "to be filled by o.e.m.",
		"default string", "system product name",
		"system manufacturer":

		return ""
	}

	return value
}

func (r firmwareRecord) text(offset int) string {

	index := int(r.byteAt(offset))

	if index == 0 || index > len(r.strings) {
		return ""
	}

	return cleanFirmwareString(
		r.strings[index-1],
	)
}

func processorCount(
	r firmwareRecord,
	legacyOffset int,
	extendedOffset int,
) uint32 {

	value := r.byteAt(legacyOffset)

	if value == 0xff {

		return uint32(
			r.wordAt(extendedOffset),
		)
	}

	return uint32(value)
}

func memoryType(value byte) string {

	names := map[byte]string{
		0x0f: "SDRAM",
		0x12: "DDR",
		0x13: "DDR2",
		0x18: "DDR3",
		0x1a: "DDR4",
		0x1b: "LPDDR",
		0x1c: "LPDDR2",
		0x1d: "LPDDR3",
		0x1e: "LPDDR4",
		0x20: "HBM",
		0x21: "HBM2",
		0x22: "DDR5",
		0x23: "LPDDR5",
		0x24: "HBM3",
	}

	return names[value]
}

func memoryFormFactor(value byte) string {

	names := map[byte]string{
		0x05: "Chip",
		0x08: "DIMM",
		0x09: "TSOP",
		0x0b: "RIMM",
		0x0c: "SODIMM",
		0x0f: "FB-DIMM",
		0x10: "Die",
	}

	return names[value]
}

func memorySpeed(
	r firmwareRecord,
	legacyOffset int,
	extendedOffset int,
) uint32 {

	legacy := r.wordAt(legacyOffset)

	if legacy == 0xffff {

		return r.dwordAt(extendedOffset)
	}

	return uint32(legacy)
}

func moduleCapacity(
	r firmwareRecord,
) (*uint64, bool) {

	// The mandatory size field must be present.
	if len(r.formatted) < 0x0e {
		return nil, false
	}

	size := r.wordAt(0x0c)

	if size == 0 {

		return nil, true
	}

	if size == 0xffff {

		// Installed device with unknown capacity.
		return nil, false
	}

	var capacity uint64

	switch {

	case size == 0x7fff:

		extended := r.dwordAt(0x1c)

		if extended == 0 ||
			extended&0x80000000 != 0 {

			return nil, false
		}

		capacity = uint64(extended) * 1024 * 1024

	case size&0x8000 != 0:

		capacity = uint64(
			size&0x7fff,
		) * 1024

	default:

		capacity = uint64(size) * 1024 * 1024
	}

	if capacity == 0 {
		return nil, false
	}

	return &capacity, false
}

func ParseRawSMBIOS(
	raw []byte,
	now time.Time,
) (ipc.FirmwareInventory, error) {

	result := ipc.FirmwareInventory{
		Source:     "SMBIOS",
		MeasuredAt: now.UTC().Format(time.RFC3339Nano),
	}

	if len(raw) < 8 || len(raw) > MaxFirmwareBytes {

		return result, fmt.Errorf(
			"invalid raw SMBIOS buffer",
		)
	}

	result.SMBIOSMajor = raw[1]
	result.SMBIOSMinor = raw[2]

	tableLength := binary.LittleEndian.Uint32(raw[4:8])

	if tableLength == 0 ||
		uint64(tableLength) > uint64(len(raw)-8) {

		return result, fmt.Errorf(
			"invalid SMBIOS table length",
		)
	}

	table := raw[8 : 8+int(tableLength)]

	seen := make(map[uint16]bool)
	records := 0
	ended := false

	for len(table) > 0 {

		records++

		if records > 8192 || len(table) < 4 {

			return result, fmt.Errorf(
				"invalid SMBIOS record inventory",
			)
		}

		length := int(table[1])

		if length < 4 || length > len(table) {

			return result, fmt.Errorf(
				"invalid SMBIOS structure length",
			)
		}

		trailing := table[length:]

		terminator := bytes.Index(
			trailing,
			[]byte{0, 0},
		)

		if terminator < 0 {

			return result, fmt.Errorf(
				"missing SMBIOS string terminator",
			)
		}

		record := firmwareRecord{
			kind:      table[0],
			handle:    binary.LittleEndian.Uint16(table[2:4]),
			formatted: table[:length],
		}

		if terminator > 0 {

			record.strings = strings.Split(
				string(trailing[:terminator]),
				"\x00",
			)
		}

		table = trailing[terminator+2:]

		if record.kind == 127 {

			ended = true
			break
		}

		if seen[record.handle] {

			return result, fmt.Errorf(
				"duplicate SMBIOS handle",
			)
		}

		seen[record.handle] = true

		switch record.kind {

		case 0:

			if result.Firmware == nil {

				result.Firmware = &ipc.FirmwareInformation{
					Vendor:      record.text(4),
					Version:     record.text(5),
					ReleaseDate: record.text(8),
				}
			}

		case 1:

			if result.Computer == nil {

				result.Computer = &ipc.ComputerInformation{
					Manufacturer: record.text(4),
					Product:      record.text(5),
					Version:      record.text(6),
				}
			}

		case 2:

			result.Motherboards = append(
				result.Motherboards,
				ipc.MotherboardInformation{
					Manufacturer: record.text(4),
					Product:      record.text(5),
					Revision:     record.text(6),
				},
			)

		case 4:

			// Bit 6 indicates a populated CPU socket.
			if record.byteAt(0x18)&0x40 == 0 {
				continue
			}

			result.Processors = append(
				result.Processors,
				ipc.ProcessorPackageInformation{
					Handle:           record.handle,
					Socket:           record.text(4),
					Manufacturer:     record.text(7),
					Model:            record.text(0x10),
					InstalledCores:   processorCount(record, 0x23, 0x2a),
					EnabledCores:     processorCount(record, 0x24, 0x2c),
					InstalledThreads: processorCount(record, 0x25, 0x2e),
					FirmwareMaxMHz:   uint32(record.wordAt(0x14)),
				},
			)

		case 17:

			if len(record.formatted) < 0x0e {

				return result, fmt.Errorf(
					"truncated memory device",
				)
			}

			capacity, empty := moduleCapacity(record)

			if empty {

				result.EmptyMemoryDevices++
				continue
			}

			module := ipc.MemoryModuleInformation{
				Handle:        record.handle,
				Locator:       record.text(0x10),
				Bank:          record.text(0x11),
				Manufacturer:  record.text(0x17),
				PartNumber:    record.text(0x1a),
				MemoryType:    memoryType(record.byteAt(0x12)),
				FormFactor:    memoryFormFactor(record.byteAt(0x0e)),
				CapacityBytes: capacity,
			}

			// SMBIOS 3.1 and newer explicitly use MT/s.
			// Older firmware speed semantics remain omitted.
			if result.SMBIOSMajor > 3 ||
				(result.SMBIOSMajor == 3 && result.SMBIOSMinor >= 1) {

				module.RatedMTps = memorySpeed(record, 0x15, 0x54)
				module.ConfiguredMTps = memorySpeed(record, 0x20, 0x58)
			}

			result.MemoryModules = append(
				result.MemoryModules,
				module,
			)
		}
	}

	if !ended {

		return result, fmt.Errorf(
			"missing SMBIOS end-of-table record",
		)
	}

	return result, nil
}
