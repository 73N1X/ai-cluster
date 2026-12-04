package systemhw

import (
	"ai-cluster/ipc"
	"encoding/binary"
	"fmt"
	"math/big"
)

const nvmeHealthLogSize = 512

func nvmeCounter(raw []byte) *big.Int {

	reversed := make([]byte, len(raw))

	for i := range raw {
		reversed[len(raw)-1-i] = raw[i]
	}

	return new(big.Int).SetBytes(reversed)
}

func nvmeTemperature(kelvin uint16) *float64 {

	if kelvin == 0 || kelvin == 0xffff {
		return nil
	}

	value := float64(kelvin) - 273.15

	if value < -80 || value > 200 {
		return nil
	}

	return &value
}

func ParseNVMeHealthLog(
	raw []byte,
) (*ipc.NVMeHealthInformation, error) {

	if len(raw) < nvmeHealthLogSize {

		return nil, fmt.Errorf(
			"truncated NVMe health log",
		)
	}

	raw = raw[:nvmeHealthLogSize]

	result := &ipc.NVMeHealthInformation{
		CriticalWarning: raw[0],
		TemperatureC: nvmeTemperature(
			binary.LittleEndian.Uint16(raw[1:3]),
		),
		PercentageUsed: raw[5],
	}

	if raw[3] <= 100 {
		value := raw[3]
		result.AvailableSparePct = &value
	}

	if raw[4] <= 100 {
		value := raw[4]
		result.AvailableSpareThresholdPct = &value
	}

	read := nvmeCounter(raw[32:48])
	written := nvmeCounter(raw[48:64])

	// Zero data units can mean that this
	// particular counter is not reported.
	if read.Sign() > 0 {

		result.DataUnitsRead = read.String()

		result.EstimatedBytesRead = new(big.Int).
			Mul(read, big.NewInt(512000)).
			String()
	}

	if written.Sign() > 0 {

		result.DataUnitsWritten = written.String()

		result.EstimatedBytesWritten = new(big.Int).
			Mul(written, big.NewInt(512000)).
			String()
	}

	result.HostReadCommands =
		nvmeCounter(raw[64:80]).String()

	result.HostWriteCommands =
		nvmeCounter(raw[80:96]).String()

	result.ControllerBusyMinutes =
		nvmeCounter(raw[96:112]).String()

	result.PowerCycles =
		nvmeCounter(raw[112:128]).String()

	result.PowerOnHours =
		nvmeCounter(raw[128:144]).String()

	result.UnsafeShutdowns =
		nvmeCounter(raw[144:160]).String()

	result.MediaErrors =
		nvmeCounter(raw[160:176]).String()

	result.ErrorLogEntries =
		nvmeCounter(raw[176:192]).String()

	for index := 0; index < 8; index++ {

		offset := 200 + index*2

		temperature := nvmeTemperature(
			binary.LittleEndian.Uint16(
				raw[offset : offset+2],
			),
		)

		if temperature == nil {
			continue
		}

		result.Temperatures = append(
			result.Temperatures,
			ipc.StorageTemperature{
				Sensor:       uint8(index + 1),
				TemperatureC: *temperature,
			},
		)
	}

	return result, nil
}
