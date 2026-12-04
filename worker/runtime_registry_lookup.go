package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"path/filepath"
)

func loadInstalledRuntimeRegistry(
	ctx context.Context,
	dataDir string,
	runtimeID string,
) (*protocol.RuntimeDistribution, string, error) {

	registry, err := readRuntimeRegistry(dataDir)

	if err != nil {
		return nil, "", err
	}

	catalog, err := verifyRuntimeCatalog(
		registry.Catalog,
	)

	if err != nil {
		return nil, "", err
	}

	previousCatalog := catalog

	acceptedData := []byte(registry.Catalog)

	if err := acceptRuntimeCatalog(
		ctx,
		acceptedData,
		dataDir,
	); err != nil {

		latestData, latestCatalog, recoveryErr :=
			readAcceptedRuntimeCatalog(
				dataDir,
				catalog.Channel,
			)

		if recoveryErr != nil {
			return nil, "", err
		}

		if latestCatalog.Sequence <= catalog.Sequence {
			return nil, "", err
		}

		if err := acceptRuntimeCatalog(
			ctx,
			latestData,
			dataDir,
		); err != nil {
			return nil, "", err
		}

		catalog = latestCatalog
	}

	if runtimeID == "" {
		runtimeID = registry.RuntimeID
	}

	registered := runtimeID == registry.RuntimeID

	for _, id := range registry.InstalledRuntimeIDs {
		if id == runtimeID {
			registered = true
			break
		}
	}

	if !registered {
		return nil, "", fmt.Errorf(
			"runtime is not registered as installed",
		)
	}

	if _, err := findRuntimeDistribution(
		previousCatalog,
		runtimeID,
	); err != nil {

		return nil, "", fmt.Errorf(
			"runtime missing from installation catalog",
		)
	}

	distribution, err := findRuntimeDistribution(
		catalog,
		runtimeID,
	)

	if err != nil {
		return nil, "", err
	}

	directory := filepath.Join(
		dataDir,
		"runtimes",
		distribution.Engine,
		distribution.ID,
	)

	return distribution, directory, nil
}
