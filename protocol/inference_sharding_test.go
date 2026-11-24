package protocol

import "testing"

func shardTestDevices() []InferenceShardDevice {

	const gib uint64 = 1024 * 1024 * 1024

	return []InferenceShardDevice{
		{
			GPUUUID:    "GPU-11111111-1111-1111-1111-111111111111",
			ResourceID: "pci/0000:01:00.0",
			TotalBytes: 24 * gib,
			FreeBytes:  22 * gib,
		},
		{
			GPUUUID:    "GPU-22222222-2222-2222-2222-222222222222",
			ResourceID: "pci/0000:02:00.0",
			TotalBytes: 16 * gib,
			FreeBytes:  14 * gib,
		},
	}
}

func TestInferenceLayerShardingUnequalDevices(t *testing.T) {

	const gib uint64 = 1024 * 1024 * 1024

	devices := shardTestDevices()

	plan, err := PlanInferenceLayerSharding(
		30*gib,
		4096,
		devices,
	)

	if err != nil {
		t.Fatal(err)
	}

	if len(plan.Allocations) != 2 ||
		plan.SplitMode != "layer" {

		t.Fatal("Invalid shard plan")
	}

	var weights uint64

	for i, allocation := range plan.Allocations {

		weights += allocation.WeightBytes

		if allocation.RequiredBytes >
			devices[i].FreeBytes {

			t.Fatal("GPU memory overcommitted")
		}

		t.Logf(
			"GPU=%s weight=%d required=%d",
			allocation.ResourceID,
			allocation.WeightBytes,
			allocation.RequiredBytes,
		)
	}

	if weights != 30*gib {
		t.Fatal("Incomplete model distribution")
	}

	if plan.Allocations[0].WeightBytes <=
		plan.Allocations[1].WeightBytes {

		t.Fatal("Asymmetric GPU capacities ignored")
	}
}

func TestInferenceLayerShardingInvalidPlans(t *testing.T) {

	const gib uint64 = 1024 * 1024 * 1024

	t.Run("insufficient memory", func(t *testing.T) {

		_, err := PlanInferenceLayerSharding(
			40*gib, 4096, shardTestDevices(),
		)

		if err == nil {
			t.Fatal("Oversized model accepted")
		}
	})

	t.Run("duplicate PCI", func(t *testing.T) {

		devices := shardTestDevices()

		devices[1].ResourceID =
			devices[0].ResourceID

		_, err := PlanInferenceLayerSharding(
			30*gib, 4096, devices,
		)

		if err == nil {
			t.Fatal("Duplicate physical GPU accepted")
		}
	})

	t.Run("duplicate UUID", func(t *testing.T) {

		devices := shardTestDevices()

		devices[1].GPUUUID =
			devices[0].GPUUUID

		_, err := PlanInferenceLayerSharding(
			30*gib, 4096, devices,
		)

		if err == nil {
			t.Fatal("Duplicate GPU UUID accepted")
		}
	})

	t.Run("invalid free memory", func(t *testing.T) {

		devices := shardTestDevices()

		devices[1].FreeBytes =
			devices[1].TotalBytes + 1

		_, err := PlanInferenceLayerSharding(
			30*gib, 4096, devices,
		)

		if err == nil {
			t.Fatal("Invalid memory telemetry accepted")
		}
	})

	t.Run("single GPU", func(t *testing.T) {

		_, err := PlanInferenceLayerSharding(
			10*gib, 4096, shardTestDevices()[:1],
		)

		if err == nil {
			t.Fatal("Single GPU accepted as shard group")
		}
	})
}
