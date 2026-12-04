package systemhw

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestNVMeHealthLog(t *testing.T) {

	raw := make([]byte, 512)

	raw[0] = 4
	raw[3] = 98
	raw[4] = 10
	raw[5] = 125

	binary.LittleEndian.PutUint16(
		raw[1:3],
		323,
	)

	binary.LittleEndian.PutUint64(
		raw[32:48],
		1000,
	)

	binary.LittleEndian.PutUint64(
		raw[48:64],
		2000,
	)

	binary.LittleEndian.PutUint64(
		raw[128:144],
		500,
	)

	binary.LittleEndian.PutUint16(
		raw[200:202],
		330,
	)

	result, err := ParseNVMeHealthLog(raw)

	if err != nil {
		t.Fatal(err)
	}

	if result.TemperatureC == nil ||
		math.Abs(*result.TemperatureC-49.85) > 0.001 {

		t.Fatal("incorrect temperature conversion")
	}

	if result.PercentageUsed != 125 {
		t.Fatal("wear percentage truncated")
	}

	if result.CriticalWarning != 4 {
		t.Fatal("critical warning lost")
	}

	if result.EstimatedBytesRead != "512000000" ||
		result.EstimatedBytesWritten != "1024000000" {

		t.Fatal("incorrect NVMe data unit conversion")
	}

	if result.PowerOnHours != "500" {
		t.Fatal("incorrect power-on hours")
	}

	if len(result.Temperatures) != 1 {
		t.Fatal("invalid optional thermal sensors")
	}
}

func TestNVMeCounter128Bit(t *testing.T) {

	raw := make([]byte, 16)
	raw[8] = 1

	if nvmeCounter(raw).String() != "18446744073709551616" {

		t.Fatal("128-bit counter truncated")
	}
}

func TestNVMeUnsupportedTemperature(t *testing.T) {

	raw := make([]byte, 512)

	result, err := ParseNVMeHealthLog(raw)

	if err != nil {
		t.Fatal(err)
	}

	if result.TemperatureC != nil ||
		len(result.Temperatures) != 0 ||
		result.EstimatedBytesRead != "" {

		t.Fatal("unsupported measurements fabricated")
	}

	if _, err := ParseNVMeHealthLog(raw[:511]); err == nil {

		t.Fatal("truncated log accepted")
	}
}
