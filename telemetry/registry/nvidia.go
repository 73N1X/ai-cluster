package registry

import (
	"ai-cluster/ipc"
	hwmon "ai-cluster/telemetry"
	"ai-cluster/telemetry/identity"

	"fmt"
	"sort"
	"strings"
	"time"
)

func MergeNVIDIA(
	binding identity.Binding,
	nvml *ipc.GPUSensors,
	nvapi *ipc.GPUSensors,
	now time.Time,
) (ipc.GPUMonitorSnapshot, error) {

	result := ipc.GPUMonitorSnapshot{
		Identity: binding,
		MeasuredAt: now.UTC().Format(
			time.RFC3339Nano,
		),
	}

	uuid := strings.ToLower(
		strings.TrimSpace(binding.UUID),
	)

	luid := identity.CanonicalLUID(binding.LUID)

	if binding.VendorID != 0x10de ||
		binding.NodeMask != 1 ||
		uuid == "" ||
		luid == "" {

		return result, fmt.Errorf(
			"invalid NVIDIA binding",
		)
	}

	candidates := make(
		map[string][]ipc.MonitorObservation,
	)

	sources := make(map[string]bool)

	appendSample := func(
		expected string,
		sample *ipc.GPUSensors,
	) error {

		if sample == nil {
			return nil
		}

		if sample.Source != expected {

			return fmt.Errorf(
				"invalid provider source",
			)
		}

		if expected == "NVML" {

			if !strings.EqualFold(
				strings.TrimSpace(sample.UUID),
				uuid,
			) {

				return fmt.Errorf(
					"NVML UUID conflict",
				)
			}

			if sample.AdapterLUID != "" &&
				identity.CanonicalLUID(
					sample.AdapterLUID,
				) != luid {

				return fmt.Errorf(
					"NVML LUID conflict",
				)
			}

		} else {

			if identity.CanonicalLUID(
				sample.AdapterLUID,
			) != luid {

				return fmt.Errorf(
					"NVAPI LUID conflict",
				)
			}

			if sample.UUID != "" &&
				!strings.EqualFold(
					strings.TrimSpace(sample.UUID),
					uuid,
				) {

				return fmt.Errorf(
					"NVAPI UUID conflict",
				)
			}
		}

		if !Fresh(sample.MeasuredAt, now) {
			return nil
		}

		for _, reading := range sample.MonitorReadings() {

			// Preserve legacy power fields, but defer
			// registry inclusion until the exact NVML
			// power scope is independently reviewed.
			if reading.ID == hwmon.GPUBoardPower {
				continue
			}

			definition, ok := hwmon.Lookup(
				reading.ID,
			)

			if !ok || definition.Unit != reading.Unit {
				continue
			}

			normalized, ok := hwmon.NewReading(
				reading.ID,
				reading.Value,
			)

			if !ok {
				continue
			}

			observation := ipc.MonitorObservation{
				ID:         normalized.ID,
				Unit:       normalized.Unit,
				Value:      normalized.Value,
				Source:     expected,
				MeasuredAt: sample.MeasuredAt,
			}

			candidates[normalized.ID] = append(
				candidates[normalized.ID],
				observation,
			)

			sources[expected] = true
		}

		return nil
	}

	// Existing NVML measurements retain priority
	// for overlapping normalized sensor IDs.
	if err := appendSample("NVML", nvml); err != nil {
		return result, err
	}

	if err := appendSample("NVAPI", nvapi); err != nil {
		return result, err
	}

	ids := make([]string, 0, len(candidates))

	for id := range candidates {

		ids = append(ids, id)
	}

	sort.Strings(ids)

	for _, id := range ids {

		observations := candidates[id]

		result.Sensors = append(
			result.Sensors,
			ipc.MonitorSensor{
				ID:         id,
				Selected:   observations[0],
				Candidates: observations,
			},
		)
	}

	for source := range sources {

		result.Sources = append(
			result.Sources,
			source,
		)
	}

	sort.Strings(result.Sources)

	if len(result.Sensors) == 0 {

		return result, fmt.Errorf(
			"no fresh NVIDIA sensor readings",
		)
	}

	return result, nil
}
