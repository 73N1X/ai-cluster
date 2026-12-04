package protocol

import "testing"

func TestInferenceShardInventoryValidation(t *testing.T) {

	const gib uint64 = 1024 * 1024 * 1024

	devices := shardTestDevices()

	plan, err := PlanInferenceLayerSharding(
		30*gib, 4096, devices,
	)

	if err != nil {
		t.Fatal(err)
	}

	if err := ValidateInferenceShardInventory(
		plan, devices,
	); err != nil {
		t.Fatal(err)
	}

	t.Run("memory pressure", func(t *testing.T) {

		current := shardTestDevices()

		current[0].FreeBytes =
			plan.Allocations[0].RequiredBytes - 1

		if err := ValidateInferenceShardInventory(
			plan, current,
		); err == nil {

			t.Fatal("Insufficient memory accepted")
		}
	})

	t.Run("PCI identity changed", func(t *testing.T) {

		current := shardTestDevices()

		current[0].ResourceID =
			"pci/0000:03:00.0"

		if err := ValidateInferenceShardInventory(
			plan, current,
		); err == nil {

			t.Fatal("Changed physical identity accepted")
		}
	})

	t.Run("GPU identity changed", func(t *testing.T) {

		current := shardTestDevices()

		current[0].GPUUUID =
			"GPU-33333333-3333-3333-3333-333333333333"

		if err := ValidateInferenceShardInventory(
			plan, current,
		); err == nil {

			t.Fatal("Changed GPU identity accepted")
		}
	})

	t.Run("device ordering changed", func(t *testing.T) {

		current := shardTestDevices()

		current[0], current[1] =
			current[1], current[0]

		if err := ValidateInferenceShardInventory(
			plan, current,
		); err == nil {

			t.Fatal("Changed device order accepted")
		}
	})

	t.Run("device disconnected", func(t *testing.T) {

		if err := ValidateInferenceShardInventory(
			plan, devices[:1],
		); err == nil {

			t.Fatal("Incomplete GPU inventory accepted")
		}
	})

	t.Run("invalid memory telemetry", func(t *testing.T) {

		current := shardTestDevices()

		current[0].FreeBytes =
			current[0].TotalBytes + 1

		if err := ValidateInferenceShardInventory(
			plan, current,
		); err == nil {

			t.Fatal("Invalid free memory accepted")
		}
	})

	t.Run("modified allocation", func(t *testing.T) {

		modified := *plan

		modified.Allocations = append(
			[]InferenceShardAllocation(nil),
			plan.Allocations...,
		)

		modified.Allocations[0].WeightBytes++

		if err := ValidateInferenceShardInventory(
			&modified, devices,
		); err == nil {

			t.Fatal("Modified shard plan accepted")
		}
	})
}
