package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
)

var runtimeInstallGate = make(chan struct{}, 1)

func installRuntime(
	ctx context.Context,
	distribution *protocol.RuntimeDistribution,
	compute *protocol.ComputeTelemetry,
	dataDir string,
) (string, error) {
	if err := validateRuntimeDistribution(
		distribution,
	); err != nil {
		return "", err
	}

	if !runtimeHardwareCompatibleForWorker(
		distribution,
		compute,
	) {
		return "", fmt.Errorf(
			"runtime incompatible with hardware or driver",
		)
	}

	select {
	case runtimeInstallGate <- struct{}{}:
		defer func() {
			<-runtimeInstallGate
		}()

	case <-ctx.Done():
		return "", ctx.Err()
	}

	root := filepath.Join(
		dataDir,
		"runtimes",
		"llama.cpp",
	)

	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}

	destination := filepath.Join(
		root,
		distribution.ID,
	)

	if _, err := os.Lstat(destination); err == nil {
		if err := verifyInstalledRuntime(
			ctx,
			destination,
			distribution,
		); err != nil {
			return "", fmt.Errorf(
				"existing runtime failed verification: %w",
				err,
			)
		}

		log.Printf(
			"Verified installed runtime reused: %s",
			distribution.ID,
		)

		return destination, nil

	} else if !os.IsNotExist(err) {
		return "", err
	}

	free, _, err := diskSpace(root)

	if err != nil {
		return "", err
	}

	if free < uint64(
		distribution.RequiredDiskBytes,
	) {
		return "", fmt.Errorf(
			"insufficient storage for runtime installation",
		)
	}

	archives := make([]string, 0, len(
		distribution.Packages,
	))

	for _, p := range distribution.Packages {
		log.Printf(
			"Runtime package: %s | %.2f MiB",
			p.Filename,
			float64(p.Size)/1048576,
		)

		archive, err := downloadRuntimePackage(
			ctx,
			p,
			dataDir,
		)

		if err != nil {
			return "", err
		}

		archives = append(archives, archive)
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	free, _, err = diskSpace(root)

	if err != nil {
		return "", err
	}

	if free < uint64(
		distribution.InstalledBytes+128*1024*1024,
	) {
		return "", fmt.Errorf(
			"insufficient storage for runtime extraction",
		)
	}

	staging, err := os.MkdirTemp(
		root,
		".runtime-staging-",
	)

	if err != nil {
		return "", err
	}

	defer os.RemoveAll(staging)

	for i, p := range distribution.Packages {
		log.Printf(
			"Extracting runtime package: %s",
			p.Filename,
		)

		if err := extractRuntimePackage(
			ctx,
			archives[i],
			staging,
			p,
		); err != nil {
			return "", err
		}
	}

	log.Print("Verifying complete runtime inventory")

	if err := verifyInstalledRuntime(
		ctx,
		staging,
		distribution,
	); err != nil {
		return "", err
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	if _, err := os.Lstat(destination); err == nil {
		return "", fmt.Errorf(
			"runtime destination already exists",
		)
	} else if !os.IsNotExist(err) {
		return "", err
	}

	if err := os.Rename(
		staging,
		destination,
	); err != nil {
		return "", err
	}

	log.Printf(
		"Runtime installed: %s",
		distribution.ID,
	)

	return destination, nil
}
