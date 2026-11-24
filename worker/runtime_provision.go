package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"log"
	"os"
	"time"
)

func provisionRuntime(
	ctx context.Context,
	runtimeID string,
	catalogSequence uint64,
	dataDir string,
) (protocol.RuntimeProvisionResult, error) {
	started := time.Now()

	result := protocol.RuntimeProvisionResult{
		RuntimeID: runtimeID,
	}

	finish := func(err error) (
		protocol.RuntimeProvisionResult,
		error,
	) {
		result.DurationMS = time.Since(started).
			Milliseconds()

		return result, err
	}

	if !safeRuntimeFilename(runtimeID) {
		return finish(
			fmt.Errorf("invalid runtime ID"),
		)
	}

	log.Printf(
		"Runtime provisioning requested: %s",
		runtimeID,
	)

	data, catalog, err := fetchRuntimeCatalog(ctx)

	if err != nil {
		return finish(err)
	}

	if catalogSequence == 0 ||
		catalog.Sequence != catalogSequence {
		return finish(
			fmt.Errorf("authorized catalog sequence unavailable"),
		)
	}

	result.CatalogSequence = catalog.Sequence

	distribution, err := findRuntimeDistribution(
		catalog,
		runtimeID,
	)

	if err != nil {
		return finish(err)
	}

	if err := acceptRuntimeCatalog(
		ctx,
		data,
		dataDir,
	); err != nil {
		return finish(err)
	}

	// Fresh hardware measurements before provisioning.
	compute := runIsolatedCUDAProbe(ctx)

	if ctx.Err() != nil {
		return finish(ctx.Err())
	}

	if err := os.MkdirAll(
		dataDir, 0700,
	); err != nil {
		return finish(err)
	}

	free, total, err := diskSpace(dataDir)

	if err != nil {
		return finish(err)
	}

	compute.DiskFreeBytes = free
	compute.DiskTotalBytes = total

	if !runtimeHardwareCompatibleForWorker(
		distribution,
		&compute,
	) {
		return finish(
			fmt.Errorf(
				"runtime incompatible with hardware or driver",
			),
		)
	}

	directory, err := installRuntime(
		ctx,
		distribution,
		&compute,
		dataDir,
	)

	if err != nil {
		return finish(err)
	}

	result.Installed = true

	log.Printf(
		"Running CUDA backend probe: %s",
		runtimeID,
	)

	probe, err := probeInstalledRuntime(
		ctx,
		directory,
		distribution,
	)

	if err != nil {
		log.Printf(
			"Runtime probe output: %s",
			probe.Output,
		)

		return finish(err)
	}

	if !probe.Ready ||
		len(probe.Devices) == 0 {
		return finish(
			fmt.Errorf("runtime CUDA probe unsuccessful"),
		)
	}

	if err := persistRuntimeRegistry(
		ctx,
		dataDir,
		data,
		runtimeID,
	); err != nil {
		return finish(err)
	}

	setRuntimeHealth(runtimeHealthState{
		ID:         distribution.ID,
		Ready:      true,
		Version:    distribution.Version,
		MeasuredAt: time.Now().UTC(),
	})

	result.Ready = true
	result.Devices = probe.Devices

	log.Printf(
		"Runtime CUDA backend ready: %s",
		runtimeID,
	)

	return finish(nil)
}
