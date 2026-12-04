package adl

import (
	hwmon "ai-cluster/telemetry"
	"fmt"
	"sort"
	"time"
)

type Adapter struct {
	Index    int32  `json:"index"`
	Vendor   int32  `json:"vendor"`
	Bus      int32  `json:"bus"`
	Device   int32  `json:"device"`
	Function int32  `json:"function"`
	Name     string `json:"name"`
	Present  bool   `json:"present"`
	Exists   bool   `json:"exists"`
}

type AdapterGroup struct {
	PCIBusID string  `json:"pci_bus_id"`
	Indices  []int32 `json:"indices"`
}

type RawSensor struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Supported int32  `json:"supported"`
	Value     int32  `json:"value"`
	Status    string `json:"status"`
}

type SensorPair struct {
	Supported int32
	Value     int32
}

type Snapshot struct {
	Source         string          `json:"source"`
	PCIBusID       string          `json:"pci_bus_id"`
	AdapterIndex   int32           `json:"adapter_index"`
	LogicalIndices []int32         `json:"logical_indices"`
	MeasuredAt     string          `json:"measured_at"`
	Readings       []hwmon.Reading `json:"readings"`
	Raw            []RawSensor     `json:"raw"`
}

func GroupAdapters(adapters []Adapter) []AdapterGroup {
	groups := make(map[string]map[int32]bool)

	for _, a := range adapters {
		// ADL reports AMD vendor ID as decimal 1002
		// on the validated Windows runtime.
		if a.Vendor != 1002 && a.Vendor != 0x1002 {
			continue
		}

		if !a.Exists || a.Index < 0 ||
			a.Bus < 0 || a.Bus > 255 ||
			a.Device < 0 || a.Device > 31 ||
			a.Function < 0 || a.Function > 7 {
			continue
		}

		// Reject an unknown/default zero BDF.
		if a.Bus == 0 && a.Device == 0 && a.Function == 0 {
			continue
		}

		pci := fmt.Sprintf(
			"%02x:%02x.%x",
			a.Bus, a.Device, a.Function,
		)

		if groups[pci] == nil {
			groups[pci] = make(map[int32]bool)
		}

		groups[pci][a.Index] = true
	}

	var result []AdapterGroup

	for pci, indices := range groups {
		g := AdapterGroup{PCIBusID: pci}

		for index := range indices {
			g.Indices = append(g.Indices, index)
		}

		sort.Slice(g.Indices, func(i, j int) bool {
			return g.Indices[i] < g.Indices[j]
		})

		result = append(result, g)
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].PCIBusID < result[j].PCIBusID
	})

	return result
}

func Normalize(
	group AdapterGroup,
	index int32,
	sensors []SensorPair,
	measuredAt time.Time,
) Snapshot {

	result := Snapshot{
		Source:         "ADL",
		PCIBusID:       group.PCIBusID,
		AdapterIndex:   index,
		LogicalIndices: append([]int32(nil), group.Indices...),
		MeasuredAt:     measuredAt.UTC().Format(time.RFC3339Nano),
		Readings:       make([]hwmon.Reading, 0),
		Raw:            make([]RawSensor, 0),
	}

	for id, sensor := range sensors {

		if sensor.Supported == 0 {
			continue
		}

		name := sensorNames[id]

		if name == "" {
			name = "UNKNOWN"
		}

		raw := RawSensor{
			ID:        id,
			Name:      name,
			Supported: sensor.Supported,
			Value:     sensor.Value,
			Status:    "unmapped",
		}

		mapping, ok := sensorMappings[id]

		switch {

		case sensor.Supported != 1:
			raw.Status = "invalid_support_flag"

		case !ok:
			// Preserve unknown units without guessing.

		case sensor.Value == 0 &&
			(mapping.ID == hwmon.GPUVRMVDDCTemperature ||
				mapping.ID == hwmon.GPUVRMMVDD0Temperature ||
				mapping.ID == hwmon.GPUVRMMVDD1Temperature):

			raw.Status = "suspect_zero_temperature"

		default:

			value := float64(sensor.Value) * mapping.Scale

			reading, valid := hwmon.NewReading(
				mapping.ID, value,
			)

			if !valid {
				raw.Status = "invalid_value"
			} else {
				raw.Status = "valid"
				result.Readings = append(
					result.Readings, reading,
				)
			}
		}

		result.Raw = append(result.Raw, raw)
	}

	return result
}
