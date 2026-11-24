package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"log"
	"time"
)

func provisionModel(
	ctx context.Context,
	modelID string,
	catalogSequence uint64,
	dataDir string,
) (protocol.ModelProvisionResult, error) {
	started := time.Now()

	result := protocol.ModelProvisionResult{
		ModelID: modelID,
	}

	finish := func(
		err error,
	) (protocol.ModelProvisionResult, error) {
		result.DurationMS =
			time.Since(started).Milliseconds()

		return result, err
	}

	if !modelIDPattern.MatchString(modelID) ||
		catalogSequence == 0 {
		return finish(
			fmt.Errorf("invalid model provisioning request"),
		)
	}

	data, catalog, err := fetchModelCatalog(ctx)

	if err != nil {
		return finish(err)
	}

	if catalog.Sequence != catalogSequence {
		return finish(
			fmt.Errorf("unexpected model catalog sequence"),
		)
	}

	result.CatalogSequence = catalog.Sequence

	model, err := findModelDistribution(
		catalog, modelID,
	)

	if err != nil {
		return finish(err)
	}

	if err := acceptModelCatalog(
		ctx, data, dataDir,
	); err != nil {
		return finish(err)
	}

	distribution, directory, err :=
		loadRuntimeRegistry(ctx, dataDir)

	if err != nil {
		return finish(
			fmt.Errorf(
				"verified runtime required: %w",
				err,
			),
		)
	}

	probe, err := probeInstalledRuntime(
		ctx,
		directory,
		distribution,
	)

	if err != nil {
		return finish(err)
	}

	if !probe.Ready {
		return finish(
			fmt.Errorf("runtime not ready"),
		)
	}

	log.Printf(
		"Model provisioning: %s | bytes=%d | files=%d",
		model.ID,
		model.DownloadBytes,
		len(model.Files),
	)

	_, err = installModel(
		ctx,
		dataDir,
		*model,
	)

	if err != nil {
		return finish(err)
	}

	if err := persistModelRegistry(
		ctx,
		dataDir,
		data,
		model.ID,
	); err != nil {
		return finish(err)
	}

	recordVerifiedModel(
		*model,
		catalog.Sequence,
	)

	result.Installed = true
	result.Verified = true
	result.FilesVerified = len(model.Files)
	result.TotalBytes = model.DownloadBytes

	log.Printf(
		"Model provisioning completed: %s",
		model.ID,
	)

	return finish(nil)
}
