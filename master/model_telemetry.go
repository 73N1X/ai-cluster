package main

import (
	"ai-cluster/protocol"
	"time"
)

const modelTelemetryTTL = 30 * time.Minute

func normalizeModelTelemetry(
	node *protocol.Node,
) {
	if node == nil || node.Compute == nil {
		return
	}

	compute := node.Compute

	if masterModelCatalog == nil ||
		len(compute.Models) > 64 {
		compute.Models = nil
		return
	}

	result := make(
		[]protocol.InstalledModelTelemetry,
		0,
		len(compute.Models),
	)

	seen := make(map[string]bool)
	now := time.Now().UTC()

	for _, installed := range compute.Models {

		model := masterModelDistribution(
			installed.ModelID,
		)

		if model == nil ||
			seen[installed.ModelID] ||
			installed.CatalogSequence !=
				masterModelCatalog.Sequence ||
			installed.Revision != model.Revision ||
			!installed.Installed ||
			!installed.Verified ||
			installed.FilesVerified != len(model.Files) ||
			installed.TotalBytes != model.DownloadBytes ||
			installed.MeasuredAt.IsZero() ||
			installed.MeasuredAt.After(
				now.Add(5*time.Minute),
			) ||
			now.Sub(installed.MeasuredAt) >
				modelTelemetryTTL {
			continue
		}

		seen[installed.ModelID] = true

		result = append(result, installed)
	}

	compute.Models = result
}

func nodeHasVerifiedModel(
	node *protocol.Node,
	modelID string,
) bool {
	if node == nil || node.Compute == nil {
		return false
	}

	normalizeModelTelemetry(node)

	for _, model := range node.Compute.Models {
		if model.ModelID == modelID {
			return true
		}
	}

	return false
}
