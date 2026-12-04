package main

import (
	"ai-cluster/internal/modelmemorycatalog"
	"ai-cluster/protocol"
	"fmt"
)

func workerMemoryCatalogSynchronized(
	node *protocol.Node,
) bool {

	if masterMemoryCatalog == nil ||
		node == nil ||
		node.Capabilities == nil {

		return false
	}

	capabilities := node.Capabilities

	return capabilities.ModelMemoryProfiles &&
		capabilities.ModelMemorySequence ==
			masterMemoryCatalogState.Sequence &&
		capabilities.ModelMemorySHA256 ==
			masterMemoryCatalogState.SHA256
}

func workerMemoryCatalogCompatible(
	node *protocol.Node,
) bool {

	if node == nil ||
		node.Capabilities == nil {

		return false
	}

	capabilities := node.Capabilities

	// Workers without active memory profiles retain
	// their legacy compatibility.
	if capabilities.ModelMemorySequence == 0 &&
		capabilities.ModelMemorySHA256 == "" {

		return true
	}

	// Active but different profiles must not silently
	// participate in a differently configured scheduler.
	return workerMemoryCatalogSynchronized(node)
}

func estimateWorkerInferenceMemory(
	node *protocol.Node,
	model *protocol.ModelDistribution,
	contextTokens int,
) (uint64, error) {

	if model == nil {

		return 0, fmt.Errorf("missing model distribution")
	}

	if !workerMemoryCatalogCompatible(node) {

		return 0, fmt.Errorf(
			"worker memory catalog is not synchronized",
		)
	}

	legacy := *model
	legacy.MemoryProfile = nil

	legacyBytes, err :=
		protocol.EstimateSingleGPUInferenceVRAM(
			&legacy,
			contextTokens,
		)

	if err != nil {
		return 0, err
	}

	profiled, found, err :=
		modelmemorycatalog.ApplyProfile(
			masterMemoryCatalog,
			model,
		)

	if err != nil {
		return 0, err
	}

	if !found {
		return legacyBytes, nil
	}

	dynamicBytes, err :=
		protocol.EstimateSingleGPUInferenceVRAM(
			profiled,
			contextTokens,
		)

	if err != nil {
		return 0, err
	}

	if workerMemoryCatalogSynchronized(node) {

		return dynamicBytes, nil
	}

	// Legacy Worker: satisfy both admission estimates.
	return max(legacyBytes, dynamicBytes), nil
}
