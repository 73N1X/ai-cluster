package main

import (
	"ai-cluster/protocol"
	"regexp"
	"strconv"
	"strings"
)

var runtimeFilenameWorkerVersionPattern = regexp.MustCompile(
	`^([0-9]+)\.([0-9]+)\.([0-9]+)-dev$`,
)

// The first DEV worker supporting extended runtime
// package filenames was 0.8.5-dev.
func workerSupportsExtendedRuntimeFilenames(version string) bool {
	matches := runtimeFilenameWorkerVersionPattern.FindStringSubmatch(version)

	if len(matches) != 4 {
		return false
	}

	var numbers [3]uint64

	for i := range numbers {
		value, err := strconv.ParseUint(matches[i+1], 10, 32)

		if err != nil {
			return false
		}

		numbers[i] = value
	}

	return numbers[0] > 0 ||
		numbers[1] > 8 ||
		(numbers[1] == 8 && numbers[2] >= 5)
}

func catalogRequiresExtendedRuntimeFilenames(
	catalog *protocol.RuntimeCatalog,
) bool {
	if catalog == nil {
		return false
	}

	for _, distribution := range catalog.Runtimes {
		for _, pkg := range distribution.Packages {
			for _, file := range pkg.Files {
				if strings.Contains(file.Path, "+") {
					return true
				}
			}
		}
	}

	return false
}

func workerSupportsRuntimeCatalog(
	node *protocol.Node,
	catalog *protocol.RuntimeCatalog,
) bool {

	if node == nil ||
		node.Capabilities == nil ||
		catalog == nil {

		return false
	}

	if catalogRequiresExtendedRuntimeFilenames(catalog) &&
		!workerSupportsExtendedRuntimeFilenames(node.Version) {
		return false
	}

	requiresMultiRuntime := false

	for _, distribution := range catalog.Runtimes {

		switch distribution.Backend {

		case "CUDA":

		case "Vulkan":
			requiresMultiRuntime = true

		default:
			return false
		}
	}

	if requiresMultiRuntime &&
		!node.Capabilities.MultiRuntimeRegistry {

		return false
	}

	return true
}

func workerSupportsRuntimeBackend(
	node *protocol.Node,
	distribution *protocol.RuntimeDistribution,
) bool {

	if node == nil ||
		node.Capabilities == nil ||
		distribution == nil {

		return false
	}

	switch distribution.Backend {

	case "CUDA":
		return true

	case "Vulkan":
		return node.Capabilities.NativeVulkanProbe &&
			node.Capabilities.MultiRuntimeRegistry

	default:
		return false
	}
}

func workerSupportsVulkanLUID(version string) bool {

	matches := runtimeFilenameWorkerVersionPattern.
		FindStringSubmatch(version)

	if len(matches) != 4 {
		return false
	}

	var numbers [3]uint64

	for i := range numbers {

		value, err := strconv.ParseUint(
			matches[i+1], 10, 32,
		)

		if err != nil {
			return false
		}

		numbers[i] = value
	}

	return numbers[0] > 0 ||
		numbers[1] > 8 ||
		(numbers[1] == 8 && numbers[2] >= 6)
}
