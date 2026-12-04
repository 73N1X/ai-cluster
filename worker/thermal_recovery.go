package main

import (
	"ai-cluster/ipc"
	"ai-cluster/telemetry/identity"
	"strings"
)

type thermalSensorRequirement struct {
	edge    bool
	hotspot bool
}

type thermalRecoveryTracker struct {
	required     map[string]thermalSensorRequirement
	unidentified bool
}

func thermalSensorIdentity(
	sensor ipc.GPUSensors,
) string {

	if uuid := normalizedSensorUUID(
		sensor.UUID,
	); uuid != "" {

		return sensor.Source + ":uuid:" + uuid
	}

	if pci := normalizeLivePCI(
		sensor.PCIBusID,
	); pci != "" {

		return sensor.Source + ":pci:" + pci
	}

	if sensor.Source == "ADLX" {
		if luid := identity.CanonicalLUID(
			sensor.AdapterLUID,
		); luid != "" {
			return sensor.Source + ":luid:" + luid
		}
	}

	return ""
}

func (t *thermalRecoveryTracker) observe(
	sensors []ipc.GPUSensors,
	config adaptivePolicyConfig,
	protected bool,
) bool {

	if !protected {

		t.required = nil
		t.unidentified = false
	}

	if t.required == nil {

		t.required = make(
			map[string]thermalSensorRequirement,
		)
	}

	observed := make(
		map[string]ipc.GPUSensors,
	)

	duplicate := make(map[string]bool)

	for _, sensor := range sensors {

		hotEdge := sensor.TemperatureC != nil &&
			*sensor.TemperatureC >= config.ThermalHigh

		hotSpot := sensor.HotspotC != nil &&
			*sensor.HotspotC >= config.HotspotHigh

		identity := thermalSensorIdentity(sensor)

		if strings.TrimSpace(identity) == "" {

			if hotEdge || hotSpot {
				t.unidentified = true
			}

			continue
		}

		if _, exists := observed[identity]; exists {
			duplicate[identity] = true
		}

		observed[identity] = sensor

		if hotEdge || hotSpot {

			requirement := t.required[identity]

			requirement.edge =
				requirement.edge || hotEdge

			requirement.hotspot =
				requirement.hotspot || hotSpot

			t.required[identity] = requirement
		}
	}

	if t.unidentified {
		return false
	}

	for identity, requirement := range t.required {

		sensor, exists := observed[identity]

		if !exists || duplicate[identity] {
			return false
		}

		if requirement.edge &&
			(sensor.TemperatureC == nil ||
				*sensor.TemperatureC > config.ThermalLow) {

			return false
		}

		if requirement.hotspot &&
			(sensor.HotspotC == nil ||
				*sensor.HotspotC > config.HotspotLow) {

			return false
		}
	}

	return true
}
