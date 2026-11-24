package protocol

import (
	"fmt"
	"strings"
)

func ValidateInferenceShardInventory(
	plan *InferenceShardPlan,
	devices []InferenceShardDevice,
) error {

	if err := ValidateInferenceShardPlan(
		plan,
	); err != nil {
		return err
	}

	if len(devices) != len(plan.Allocations) {
		return fmt.Errorf(
			"shard inventory count mismatch",
		)
	}

	for i, device := range devices {

		allocation := plan.Allocations[i]

		if !strings.EqualFold(
			device.GPUUUID,
			allocation.GPUUUID,
		) ||
			device.ResourceID != allocation.ResourceID {

			return fmt.Errorf(
				"shard device identity changed",
			)
		}

		if device.TotalBytes == 0 ||
			device.TotalBytes > maxShardDeviceBytes ||
			device.FreeBytes > device.TotalBytes {

			return fmt.Errorf(
				"invalid shard device capacity",
			)
		}

		if allocation.RequiredBytes >
			device.FreeBytes {

			return fmt.Errorf(
				"insufficient memory on shard GPU %s",
				device.ResourceID,
			)
		}
	}

	return nil
}
