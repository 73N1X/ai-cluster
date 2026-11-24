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

	var compute protocol.ComputeTelemetry

	switch distribution.Backend {

	case "CUDA":
		compute = runIsolatedCUDAProbe(ctx)

	case "Vulkan":
		vulkan := runIsolatedVulkanProbe(ctx)

		compute.MeasuredAt = time.Now().UTC()
		compute.Vulkan = &vulkan

	default:
		return finish(fmt.Errorf(
			"unsupported runtime backend",
		))
	}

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
		"Running %s backend probe: %s",
		distribution.Backend,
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
			fmt.Errorf("runtime %s probe unsuccessful", distribution.Backend),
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

	measured := time.Now().UTC()

	setInstalledRuntimeHealth(
		protocol.InstalledRuntimeTelemetry{
			ID:         distribution.ID,
			Backend:    distribution.Backend,
			Version:    distribution.Version,
			Ready:      true,
			MeasuredAt: measured,
		},
	)

	registry, err := readRuntimeRegistry(dataDir)

	if err != nil {
		return finish(err)
	}

	if registry.RuntimeID == distribution.ID {

		setRuntimeHealth(runtimeHealthState{
			ID:         distribution.ID,
			Ready:      true,
			Version:    distribution.Version,
			MeasuredAt: measured,
		})
	}

	result.Ready = true
	result.Devices = probe.Devices

	log.Printf(
		"Runtime %s backend ready: %s",
		distribution.Backend,
		runtimeID,
	)

	return finish(nil)
}
