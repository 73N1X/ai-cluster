package protocol

import "fmt"

type DistributedInferenceMeasurement struct {
	CoordinatorLayers int `json:"coordinator_layers"`
	ParticipantLayers int `json:"participant_layers"`

	CoordinatorModelBytes uint64 `json:"coordinator_model_bytes"`
	ParticipantModelBytes uint64 `json:"participant_model_bytes"`
}

func ValidateDistributedInferenceMeasurement(
	plan *DistributedInferencePlan,
	measurement *DistributedInferenceMeasurement,
) error {

	if err := ValidateDistributedInferencePlan(
		plan,
	); err != nil {
		return err
	}

	if measurement == nil ||
		measurement.CoordinatorLayers <= 0 ||
		measurement.ParticipantLayers <= 0 ||
		measurement.CoordinatorLayers > 65536 ||
		measurement.ParticipantLayers > 65536 ||
		measurement.CoordinatorLayers+
			measurement.ParticipantLayers > 65536 ||
		measurement.CoordinatorModelBytes == 0 ||
		measurement.ParticipantModelBytes == 0 ||
		measurement.CoordinatorModelBytes >
			plan.Coordinator.FreeBytes ||
		measurement.ParticipantModelBytes >
			plan.Participant.FreeBytes {

		return fmt.Errorf(
			"invalid distributed GPU measurements",
		)
	}

	return nil
}
