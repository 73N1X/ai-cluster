package registry

import (
	"ai-cluster/ipc"
	hwmon "ai-cluster/telemetry"
	"ai-cluster/telemetry/adl"
	"ai-cluster/telemetry/identity"
	"fmt"
	"sort"
	"strings"
	"time"
)

const MaxSampleAge = 10 * time.Second

type Observation = ipc.MonitorObservation
type Sensor = ipc.MonitorSensor
type DeviceSnapshot = ipc.GPUMonitorSnapshot

func Fresh(timestamp string, now time.Time) bool {
	measured, err := time.Parse(
		time.RFC3339Nano, timestamp,
	)

	if err != nil || measured.After(now) {
		return false
	}

	return now.Sub(measured) <= MaxSampleAge
}

func priority(source string) int {
	switch source {
	case "ADLX":
		return 0
	case "ADL":
		return 1
	default:
		return 100
	}
}

func collect(
	destination map[string][]Observation,
	source string,
	timestamp string,
	readings []hwmon.Reading,
	now time.Time,
) error {

	if !Fresh(timestamp, now) {
		return nil
	}

	seen := make(map[string]bool)

	for _, reading := range readings {

		if seen[reading.ID] {
			return fmt.Errorf(
				"duplicate sensor %s from %s",
				reading.ID, source,
			)
		}

		seen[reading.ID] = true

		definition, ok := hwmon.Lookup(reading.ID)

		if !ok || definition.Unit != reading.Unit {
			continue
		}

		normalized, ok := hwmon.NewReading(
			reading.ID, reading.Value,
		)

		if !ok {
			continue
		}

		// Board power semantics in ADLX remain subject
		// to explicit verification. Preserve the original
		// reading in the diagnostic provider output.
		if source == "ADLX" &&
			normalized.ID == hwmon.GPUBoardPower {
			continue
		}

		destination[normalized.ID] = append(
			destination[normalized.ID],
			Observation{
				ID:         normalized.ID,
				Unit:       normalized.Unit,
				Value:      normalized.Value,
				Source:     source,
				MeasuredAt: timestamp,
			},
		)
	}

	return nil
}

// MergeAMD accepts a previously reconciled identity from
// the current host and boot session.
//
// This is an experimental diagnostic projection, not
// an authorization mechanism for scheduler or thermal policy.
func MergeAMD(
	binding identity.Binding,
	adlxSamples []ipc.GPUSensors,
	adlSamples []adl.Snapshot,
	now time.Time,
) (DeviceSnapshot, error) {

	result := DeviceSnapshot{
		Identity:   binding,
		MeasuredAt: now.UTC().Format(time.RFC3339Nano),
		Sources:    make([]string, 0),
		Sensors:    make([]Sensor, 0),
	}

	luid := identity.CanonicalLUID(binding.LUID)
	bdf := identity.CanonicalBDF(binding.BDF)

	if strings.TrimSpace(binding.UUID) == "" ||
		luid == "" || bdf == "" ||
		binding.VendorID != 0x1002 ||
		binding.NodeMask != 1 {

		return result, fmt.Errorf(
			"invalid AMD device binding",
		)
	}

	candidates := make(map[string][]Observation)

	adlxCount := 0
	adlCount := 0

	for _, sample := range adlxSamples {

		sampleLUID := identity.CanonicalLUID(
			sample.AdapterLUID,
		)

		sampleBDF := identity.CanonicalBDF(
			sample.PCIBusID,
		)

		if sampleLUID != luid {

			if sampleBDF == bdf {
				return result, fmt.Errorf(
					"ADLX PCI/LUID identity conflict",
				)
			}

			continue
		}

		adlxCount++

		if adlxCount != 1 {
			return result, fmt.Errorf(
				"duplicate ADLX adapter sample",
			)
		}

		if sample.Source != "ADLX" {
			return result, fmt.Errorf(
				"unexpected ADLX source",
			)
		}

		if sample.UUID != "" &&
			!strings.EqualFold(sample.UUID, binding.UUID) {

			return result, fmt.Errorf(
				"ADLX UUID identity conflict",
			)
		}

		if sample.PCIBusID != "" &&
			sampleBDF != bdf {

			return result, fmt.Errorf(
				"ADLX PCI identity conflict",
			)
		}

		if err := collect(
			candidates,
			"ADLX",
			sample.MeasuredAt,
			sample.MonitorReadings(),
			now,
		); err != nil {

			return result, err
		}
	}

	for _, sample := range adlSamples {

		if identity.CanonicalBDF(
			sample.PCIBusID,
		) != bdf {

			continue
		}

		adlCount++

		if adlCount != 1 {
			return result, fmt.Errorf(
				"duplicate ADL physical sample",
			)
		}

		if sample.Source != "ADL" {
			return result, fmt.Errorf(
				"unexpected ADL source",
			)
		}

		if err := collect(
			candidates,
			"ADL",
			sample.MeasuredAt,
			sample.Readings,
			now,
		); err != nil {

			return result, err
		}
	}

	ids := make([]string, 0, len(candidates))

	for id := range candidates {
		ids = append(ids, id)
	}

	sort.Strings(ids)

	sources := make(map[string]bool)

	for _, id := range ids {

		observations := candidates[id]

		sort.Slice(observations, func(i, j int) bool {

			return priority(observations[i].Source) <
				priority(observations[j].Source)
		})

		for _, observation := range observations {
			sources[observation.Source] = true
		}

		result.Sensors = append(result.Sensors, Sensor{
			ID:         id,
			Selected:   observations[0],
			Candidates: observations,
		})
	}

	for source := range sources {
		result.Sources = append(result.Sources, source)
	}

	sort.Strings(result.Sources)

	if len(result.Sensors) == 0 {
		return result, fmt.Errorf(
			"no fresh validated sensor readings",
		)
	}

	return result, nil
}
