package main

import "testing"

func TestVulkanMemoryAccounting(t *testing.T) {
	const gib = uint64(1024 * 1024 * 1024)

	heaps := []vulkanMemoryHeap{
		{
			Size:        8 * gib,
			DeviceLocal: true,
			Budget:      7 * gib,
			Usage:       2 * gib,
		},
		{
			Size:        16 * gib,
			DeviceLocal: false,
			Budget:      12 * gib,
			Usage:       3 * gib,
		},
	}

	result, err := calculateVulkanMemory(heaps, true)

	if err != nil {
		t.Fatal(err)
	}

	if result.Total != 8*gib ||
		result.Budget != 7*gib ||
		result.Usage != 2*gib ||
		result.Available != 5*gib {

		t.Fatalf("Incorrect accounting: %+v", result)
	}
}

func TestVulkanMemoryWithoutBudget(t *testing.T) {
	result, err := calculateVulkanMemory(
		[]vulkanMemoryHeap{
			{Size: 8192, DeviceLocal: true},
		},
		false,
	)

	if err != nil {
		t.Fatal(err)
	}

	if result.Total != 8192 || result.Available != 0 {
		t.Fatal("Unknown memory budget was treated as available memory")
	}
}

func TestVulkanMemoryBudgetClamping(t *testing.T) {
	result, err := calculateVulkanMemory(
		[]vulkanMemoryHeap{
			{
				Size:        8192,
				DeviceLocal: true,
				Budget:      10000,
				Usage:       2048,
			},
		},
		true,
	)

	if err != nil {
		t.Fatal(err)
	}

	if result.Budget != 8192 ||
		result.Available != 6144 {

		t.Fatal("Budget was not clamped to physical capacity")
	}
}

func TestVulkanMemoryOverBudget(t *testing.T) {
	result, err := calculateVulkanMemory(
		[]vulkanMemoryHeap{
			{
				Size:        8192,
				DeviceLocal: true,
				Budget:      4096,
				Usage:       6144,
			},
		},
		true,
	)

	if err != nil {
		t.Fatal(err)
	}

	if result.Available != 0 {
		t.Fatal("Over-budget heap has available memory")
	}
}

func TestVulkanMemoryInvalidCapacity(t *testing.T) {
	_, err := calculateVulkanMemory(
		[]vulkanMemoryHeap{
			{
				Size:        ^uint64(0),
				DeviceLocal: true,
			},
		},
		true,
	)

	if err == nil {
		t.Fatal("Invalid capacity accepted")
	}
}
