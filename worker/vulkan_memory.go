package main

import "fmt"

const vulkanMaxMemoryBytes uint64 = 16 * 1024 * 1024 * 1024 * 1024

type vulkanMemoryHeap struct {
	Size        uint64
	DeviceLocal bool
	Budget      uint64
	Usage       uint64
}

type vulkanMemoryAccounting struct {
	Total     uint64
	Budget    uint64
	Usage     uint64
	Available uint64
}

func calculateVulkanMemory(
	heaps []vulkanMemoryHeap,
	budgetSupported bool,
) (vulkanMemoryAccounting, error) {

	var result vulkanMemoryAccounting

	if len(heaps) > 16 {
		return result, fmt.Errorf("too many Vulkan memory heaps")
	}

	for _, heap := range heaps {

		if !heap.DeviceLocal {
			continue
		}

		if heap.Size > vulkanMaxMemoryBytes-result.Total {
			return vulkanMemoryAccounting{},
				fmt.Errorf("invalid Vulkan memory capacity")
		}

		result.Total += heap.Size

		if !budgetSupported {
			continue
		}

		budget := heap.Budget

		if budget > heap.Size {
			budget = heap.Size
		}

		if heap.Usage > vulkanMaxMemoryBytes-result.Usage {
			return vulkanMemoryAccounting{},
				fmt.Errorf("invalid Vulkan memory usage")
		}

		result.Budget += budget
		result.Usage += heap.Usage

		if budget > heap.Usage {
			result.Available += budget - heap.Usage
		}
	}

	return result, nil
}
