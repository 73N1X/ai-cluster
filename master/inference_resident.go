package main

import (
	"ai-cluster/protocol"
	"strings"
	"time"
)

func inferenceResidentMatch(
	node *protocol.Node,
	candidate inferenceCandidate,
	modelID string,
	sequence uint64,
	contextTokens int,
	now time.Time,
) bool {

	if node == nil ||
		node.Compute == nil ||
		masterModelCatalog == nil ||
		node.LastSeen.IsZero() ||
		node.LastSeen.After(now) ||
		now.Sub(node.LastSeen) > NodeTimeout {

		return false
	}

	for _, engine := range node.Compute.Engines {

		if engine.State != protocol.InferenceEngineIdle ||
			engine.Backend != candidate.Backend ||
			engine.RuntimeID != candidate.RuntimeID ||
			engine.ModelID != modelID ||
			engine.CatalogSequence != sequence ||
			engine.ContextTokens != contextTokens ||
			!strings.EqualFold(
				engine.GPUUUID,
				candidate.GPUUUID,
			) {

			continue
		}

		if engine.LastUsedAt == nil ||
			engine.LastUsedAt.After(now) ||
			engine.UpdatedAt.After(now) {

			continue
		}

		// Conservative margins below the Worker's
		// idle timeout and maximum engine lifetime.
		if now.Sub(*engine.LastUsedAt) >=
			45*time.Second ||
			now.Sub(engine.CreatedAt) >=
				9*time.Minute {

			continue
		}

		if !validInferenceEngineTelemetry(
			node,
			&engine,
			now,
		) {

			continue
		}

		return true
	}

	return false
}
