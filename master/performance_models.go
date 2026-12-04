package main

import (
	"ai-cluster/protocol"
	"sort"
)

type performanceModelCandidate struct {
	ModelID string
	Request *protocol.InferenceRequest
}

func performanceInstalledModelIDs(
	node *protocol.Node,
) []string {

	if node == nil ||
		node.Compute == nil ||
		masterModelCatalog == nil {

		return nil
	}

	seen := make(map[string]bool)
	models := make([]string, 0)

	for _, installed := range node.Compute.Models {

		if installed.ModelID == "" ||
			!installed.Installed ||
			!installed.Verified ||
			installed.CatalogSequence != masterModelCatalog.Sequence ||
			seen[installed.ModelID] {

			continue
		}

		if masterModelDistribution(installed.ModelID) == nil {
			continue
		}

		seen[installed.ModelID] = true

		models = append(models, installed.ModelID)
	}

	sort.Strings(models)

	return models
}

func performanceModelCandidates(
	node *protocol.Node,
) []performanceModelCandidate {

	candidates := make([]performanceModelCandidate, 0)

	for _, modelID := range performanceInstalledModelIDs(node) {

		model := masterModelDistribution(modelID)

		if model == nil {
			continue
		}

		for _, request := range performanceBenchmarkCandidates(
			node, model,
		) {

			candidates = append(
				candidates,
				performanceModelCandidate{
					ModelID: modelID,
					Request: request,
				},
			)
		}
	}

	sortPerformanceModelCandidates(candidates)

	return candidates
}

func sortPerformanceModelCandidates(
	candidates []performanceModelCandidate,
) {

	sort.SliceStable(candidates, func(i, j int) bool {

		a := candidates[i]
		b := candidates[j]

		if a.Request.ContextTokens != b.Request.ContextTokens {

			return a.Request.ContextTokens <
				b.Request.ContextTokens
		}

		if a.ModelID != b.ModelID {
			return a.ModelID < b.ModelID
		}

		if a.Request.GPUUUID != b.Request.GPUUUID {

			return a.Request.GPUUUID <
				b.Request.GPUUUID
		}

		if a.Request.Backend != b.Request.Backend {

			return a.Request.Backend <
				b.Request.Backend
		}

		return a.Request.BenchmarkRuntimeID <
			b.Request.BenchmarkRuntimeID
	})
}
