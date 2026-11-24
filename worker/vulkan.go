package main

import (
	"ai-cluster/protocol"
	"context"
	"log"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	devicePattern = regexp.MustCompile(
		`(?m)^\s*GPU[0-9]+:\s*$`,
	)

	namePattern = regexp.MustCompile(
		`(?m)^\s*deviceName\s*=\s*(.+)$`,
	)

	heapPattern = regexp.MustCompile(
		`(?m)^\s*memoryHeaps\[[0-9]+\]:\s*$`,
	)

	sizePattern = regexp.MustCompile(
		`(?m)^\s*size\s*=\s*([0-9]+)`,
	)

	budgetPattern = regexp.MustCompile(
		`(?m)^\s*budget\s*=\s*([0-9]+)`,
	)

	usagePattern = regexp.MustCompile(
		`(?m)^\s*usage\s*=\s*([0-9]+)`,
	)
)

func extractNumber(pattern *regexp.Regexp, text string) uint64 {
	match := pattern.FindStringSubmatch(text)

	if len(match) < 2 {
		return 0
	}

	value, _ := strconv.ParseUint(match[1], 10, 64)

	return value
}

func detectVulkanGPUs(includeNVIDIA bool) []protocol.GPU {
	gpus := make([]protocol.GPU, 0)

	ctx, cancel := context.WithTimeout(
		context.Background(), 20*time.Second,
	)
	defer cancel()

	output, err := exec.CommandContext(
		ctx, "vulkaninfo",
	).Output()

	if err != nil {
		log.Printf("Vulkan detection: %v", err)
		return gpus
	}

	devices := devicePattern.Split(string(output), -1)

	for _, device := range devices {
		nameMatch := namePattern.FindStringSubmatch(device)

		if len(nameMatch) < 2 {
			continue
		}

		name := strings.TrimSpace(nameMatch[1])

		if !strings.Contains(
			device, "PHYSICAL_DEVICE_TYPE_DISCRETE_GPU",
		) {
			continue
		}

		vendor := "Unknown"
		lower := strings.ToLower(name)

		switch {
		case strings.Contains(lower, "amd"),
			strings.Contains(lower, "radeon"):
			vendor = "AMD"

		case strings.Contains(lower, "nvidia"),
			strings.Contains(lower, "geforce"):
			vendor = "NVIDIA"

		case strings.Contains(lower, "intel"):
			vendor = "Intel"
		}

		if vendor == "NVIDIA" && !includeNVIDIA {
			continue
		}

		var total, available uint64

		memory := strings.SplitN(device, "memoryTypes:", 2)[0]
		heaps := heapPattern.Split(memory, -1)

		for _, heap := range heaps[1:] {
			if !strings.Contains(
				heap, "MEMORY_HEAP_DEVICE_LOCAL_BIT",
			) {
				continue
			}

			size := extractNumber(sizePattern, heap)
			budget := extractNumber(budgetPattern, heap)
			usage := extractNumber(usagePattern, heap)

			total += size

			if budget > size {
				budget = size
			}

			if budget > usage {
				available += budget - usage
			}
		}

		if total == 0 {
			continue
		}

		gpus = append(gpus, protocol.GPU{
			Name:        name,
			Vendor:      vendor,
			Backend:     "Vulkan",
			VRAMTotalMB: total / 1048576,
			VRAMFreeMB:  available / 1048576,
		})
	}

	return gpus
}
