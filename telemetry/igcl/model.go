package igcl

import (
	"ai-cluster/ipc"
	hwmon "ai-cluster/telemetry"

	"encoding/binary"
	"math"
)

type Record struct {
	DeviceID uint32         `json:"device_id"`
	Sensors  ipc.GPUSensors `json:"sensors"`
}

type measurement struct {
	Value float64
	Valid bool
}

type counterFrame struct {
	Timestamp measurement
	GPU       measurement
	Card      measurement
	Memory    measurement
	Global    measurement
	Render    measurement
	Media     measurement
}

func finite(v float64) bool {

	return !math.IsNaN(v) &&
		!math.IsInf(v, 0)
}

func item(
	buffer []byte,
	offset int,
	expectedUnit uint32,
) measurement {

	var invalid measurement

	if offset < 0 ||
		offset > len(buffer)-abiItemSize {

		return invalid
	}

	raw := buffer[offset : offset+abiItemSize]

	if raw[offItemSupported] != 1 ||
		binary.LittleEndian.Uint32(
			raw[offItemUnits:],
		) != expectedUnit {

		return invalid
	}

	kind := binary.LittleEndian.Uint32(
		raw[offItemType:],
	)

	data := raw[offItemValue:]

	var value float64

	switch kind {

	case typeINT8:
		value = float64(int8(data[0]))

	case typeUINT8:
		value = float64(data[0])

	case typeINT16:
		value = float64(int16(
			binary.LittleEndian.Uint16(data),
		))

	case typeUINT16:
		value = float64(
			binary.LittleEndian.Uint16(data),
		)

	case typeINT32:
		value = float64(int32(
			binary.LittleEndian.Uint32(data),
		))

	case typeUINT32:
		value = float64(
			binary.LittleEndian.Uint32(data),
		)

	case typeINT64:

		v := int64(
			binary.LittleEndian.Uint64(data),
		)

		if v < -(1<<53) || v > 1<<53 {
			return invalid
		}

		value = float64(v)

	case typeUINT64:

		v := binary.LittleEndian.Uint64(data)

		if v > 1<<53 {
			return invalid
		}

		value = float64(v)

	case typeFLOAT:

		value = float64(math.Float32frombits(
			binary.LittleEndian.Uint32(data),
		))

	case typeDOUBLE:

		value = math.Float64frombits(
			binary.LittleEndian.Uint64(data),
		)

	default:
		return invalid
	}

	if !finite(value) {
		return invalid
	}

	return measurement{
		Value: value,
		Valid: true,
	}
}

func counterRate(
	previous measurement,
	current measurement,
	seconds float64,
) measurement {

	if !previous.Valid ||
		!current.Valid ||
		!finite(previous.Value) ||
		!finite(current.Value) ||
		!finite(seconds) ||
		previous.Value < 0 ||
		current.Value < previous.Value ||
		seconds < 0.05 ||
		seconds > 10 {

		return measurement{}
	}

	value := (current.Value - previous.Value) / seconds

	return measurement{
		Value: value,
		Valid: finite(value),
	}
}

func addMeasurement(
	readings []hwmon.Reading,
	id string,
	value measurement,
	scale float64,
) []hwmon.Reading {

	if !value.Valid {
		return readings
	}

	return hwmon.Append(
		readings,
		id,
		value.Value*scale,
	)
}

func decodeTelemetry(
	buffer []byte,
	previous *counterFrame,
) ([]hwmon.Reading, counterFrame) {

	var readings []hwmon.Reading

	for _, entry := range []struct {
		Offset int
		Unit   uint32
		ID     string
	}{
		{offGPUClock, unitMHz, hwmon.GPUCoreClock},
		{offMemoryClock, unitMHz, hwmon.GPUMemoryClock},
		{offGPUTemperature, unitCelsius, hwmon.GPUChipMaxTemperature},
		{offMemoryTemperature, unitCelsius, hwmon.GPUMemoryTemperature},
	} {

		readings = addMeasurement(
			readings,
			entry.ID,
			item(buffer, entry.Offset, entry.Unit),
			1,
		)
	}

	for _, entry := range []struct {
		Offset int
		ID     string
	}{
		{offGPUVoltage, hwmon.GPUChipSupplyVoltage},
		{offMemoryVoltage, hwmon.GPUMemoryVoltage},
	} {

		voltage := item(
			buffer,
			entry.Offset,
			unitVolts,
		)

		if !voltage.Valid {

			voltage = item(
				buffer,
				entry.Offset,
				unitMillivolts,
			)

			voltage.Value /= 1000
		}

		readings = addMeasurement(
			readings,
			entry.ID,
			voltage,
			1,
		)
	}

	var fan measurement

	for index := 0; index < abiFanCount; index++ {

		current := item(
			buffer,
			offFans+index*abiItemSize,
			unitRPM,
		)

		if current.Valid &&
			current.Value >= 0 &&
			current.Value <= 100000 &&
			(!fan.Valid || current.Value > fan.Value) {

			fan = current
		}
	}

	readings = addMeasurement(
		readings,
		hwmon.GPUMaxFanRPM,
		fan,
		1,
	)

	current := counterFrame{
		Timestamp: item(buffer, offTimestamp, unitSeconds),
		GPU:       item(buffer, offGPUEnergy, unitJoules),
		Card:      item(buffer, offCardEnergy, unitJoules),
		Memory:    item(buffer, offMemoryEnergy, unitJoules),
		Global:    item(buffer, offGlobalActivity, unitSeconds),
		Render:    item(buffer, offRenderActivity, unitSeconds),
		Media:     item(buffer, offMediaActivity, unitSeconds),
	}

	if previous == nil ||
		!previous.Timestamp.Valid ||
		!current.Timestamp.Valid {

		return readings, current
	}

	seconds := current.Timestamp.Value -
		previous.Timestamp.Value

	for _, entry := range []struct {
		ID       string
		Previous measurement
		Current  measurement
		Scale    float64
	}{
		{hwmon.GPUASICPower, previous.GPU, current.GPU, 1},
		{hwmon.GPUBoardPower, previous.Card, current.Card, 1},
		{hwmon.GPUMemoryPower, previous.Memory, current.Memory, 1},
		{hwmon.GPUGlobalActivity, previous.Global, current.Global, 100},
		{hwmon.GPURenderActivity, previous.Render, current.Render, 100},
		{hwmon.GPUMediaActivity, previous.Media, current.Media, 100},
	} {

		value := counterRate(
			entry.Previous,
			entry.Current,
			seconds,
		)

		readings = addMeasurement(
			readings,
			entry.ID,
			value,
			entry.Scale,
		)
	}

	return readings, current
}
