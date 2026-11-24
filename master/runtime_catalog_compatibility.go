package main

import "ai-cluster/protocol"

func workerSupportsRuntimeCatalog(
	node *protocol.Node,
	catalog *protocol.RuntimeCatalog,
) bool {

	if node == nil ||
		node.Capabilities == nil ||
		catalog == nil {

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
