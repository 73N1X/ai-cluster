package main

import (
	"ai-cluster/protocol"
	"context"
	"log"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var modelHealth struct {
	sync.RWMutex
	Models map[string]protocol.InstalledModelTelemetry
}

const modelHealthTTL = 30 * time.Minute

func recordVerifiedModel(
	model protocol.ModelDistribution,
	sequence uint64,
) {
	modelHealth.Lock()
	defer modelHealth.Unlock()

	if modelHealth.Models == nil {
		modelHealth.Models = make(
			map[string]protocol.InstalledModelTelemetry,
		)
	}

	modelHealth.Models[model.ID] =
		protocol.InstalledModelTelemetry{
			ModelID:         model.ID,
			Revision:        model.Revision,
			CatalogSequence: sequence,
			Installed:       true,
			Verified:        true,
			FilesVerified:   len(model.Files),
			TotalBytes:      model.DownloadBytes,
			MeasuredAt:      time.Now().UTC(),
		}
}

func snapshotModelHealth() []protocol.InstalledModelTelemetry {
	modelHealth.RLock()
	defer modelHealth.RUnlock()

	result := make(
		[]protocol.InstalledModelTelemetry,
		0,
		len(modelHealth.Models),
	)

	for _, model := range modelHealth.Models {
		if time.Since(model.MeasuredAt) >
			modelHealthTTL {
			continue
		}

		result = append(result, model)
	}

	return result
}

var modelRecoveryComplete atomic.Bool

func refreshModelHealth(
	ctx context.Context,
	dataDir string,
) {
	for !maintenanceGate.TryLock() {

		timer := time.NewTimer(time.Second)

		select {
		case <-ctx.Done():
			timer.Stop()
			return

		case <-timer.C:
		}
	}

	defer maintenanceGate.Unlock()

	if ctx.Err() != nil {
		return
	}

	recoveryContext := ctx

	ctx, cancel := context.WithTimeout(
		ctx, 10*time.Minute,
	)

	defer cancel()

	entries, err := os.ReadDir(
		modelRegistryDirectory(dataDir),
	)

	if err != nil && !os.IsNotExist(err) {
		log.Printf(
			"Model registry scan failed: %v",
			err,
		)
		return
	}

	verified := make(
		map[string]protocol.InstalledModelTelemetry,
	)

	for _, entry := range entries {

		if ctx.Err() != nil {
			return
		}

		if !entry.Type().IsRegular() ||
			!strings.HasSuffix(
				entry.Name(), ".json",
			) {
			continue
		}

		id := strings.TrimSuffix(
			entry.Name(), ".json",
		)

		model, sequence, err :=
			loadModelRegistry(
				ctx, dataDir, id,
			)

		if err != nil {
			log.Printf(
				"Model registry rejected: %s | %v",
				id, err,
			)
			continue
		}

		directory := installedModelDirectory(
			dataDir, *model,
		)

		if err := verifyInstalledModel(
			ctx,
			directory,
			*model,
		); err != nil {
			log.Printf(
				"Installed model verification failed: %s | %v",
				id, err,
			)
			continue
		}

		verified[id] =
			protocol.InstalledModelTelemetry{
				ModelID:         id,
				Revision:        model.Revision,
				CatalogSequence: sequence,
				Installed:       true,
				Verified:        true,
				FilesVerified:   len(model.Files),
				TotalBytes:      model.DownloadBytes,
				MeasuredAt:      time.Now().UTC(),
			}
	}

	if ctx.Err() != nil {
		return
	}

	modelHealth.Lock()
	modelHealth.Models = verified
	modelHealth.Unlock()

	log.Printf(
		"Model health scan completed: %d verified models",
		len(verified),
	)

	if recoveryContext.Err() == nil && ctx.Err() == nil {
		modelRecoveryComplete.Store(true)
	}
}
