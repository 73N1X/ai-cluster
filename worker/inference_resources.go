package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"path/filepath"
	"runtime"
)

type inferenceResources struct {
	Runtime *protocol.RuntimeDistribution
	Model   *protocol.ModelDistribution

	RuntimeDirectory string
	ModelDirectory   string

	ServerExecutable string
	ModelFile        string
}

func resolveInferenceResources(
	ctx context.Context,
	dataDir string,
	modelID string,
	sequence uint64,
) (*inferenceResources, error) {

	return resolveRequestedInferenceResources(
		ctx,
		dataDir,
		modelID,
		sequence,
		"",
		"",
	)
}

func resolveRequestedInferenceResources(
	ctx context.Context,
	dataDir string,
	modelID string,
	sequence uint64,
	runtimeID string,
	backend string,

) (*inferenceResources, error) {

	if runtime.GOOS != "windows" ||
		runtime.GOARCH != "amd64" {
		return nil, fmt.Errorf(
			"unsupported inference platform",
		)
	}

	if sequence == 0 {
		return nil, fmt.Errorf(
			"invalid model catalog sequence",
		)
	}

	distribution, runtimeDir, err :=
		loadInstalledRuntimeRegistry(ctx, dataDir, runtimeID)

	if err != nil {
		return nil, fmt.Errorf(
			"runtime registry unavailable: %w",
			err,
		)
	}

	expectedBackend := effectiveInferenceBackend(backend)

	if distribution.Backend != expectedBackend {
		return nil, fmt.Errorf(
			"requested runtime backend mismatch",
		)
	}

	if runtimeID != "" &&
		distribution.ID != runtimeID {

		return nil, fmt.Errorf(
			"requested runtime identity mismatch",
		)
	}

	if err := verifyInstalledRuntime(
		ctx,
		runtimeDir,
		distribution,
	); err != nil {
		return nil, fmt.Errorf(
			"runtime verification failed: %w",
			err,
		)
	}

	model, installedSequence, err :=
		loadModelRegistry(
			ctx,
			dataDir,
			modelID,
		)

	if err != nil {
		return nil, fmt.Errorf(
			"model registry unavailable: %w",
			err,
		)
	}

	if installedSequence != sequence {
		return nil, fmt.Errorf(
			"installed model catalog sequence mismatch",
		)
	}

	modelDir := installedModelDirectory(
		dataDir, *model,
	)

	if err := verifyInstalledModel(
		ctx,
		modelDir,
		*model,
	); err != nil {
		return nil, fmt.Errorf(
			"model verification failed: %w",
			err,
		)
	}

	model, err = workerModelMemoryProfile(model)

	if err != nil {
		return nil, fmt.Errorf(
			"memory profile resolution failed: %w", err,
		)
	}

	runtimeDir, err = filepath.Abs(runtimeDir)

	if err != nil {
		return nil, err
	}

	modelDir, err = filepath.Abs(modelDir)

	if err != nil {
		return nil, err
	}

	server := distribution.Executables["server"]

	if !safeRuntimeFilename(server) ||
		server != "llama-server.exe" {
		return nil, fmt.Errorf(
			"unauthorized inference executable",
		)
	}

	if !validModelFilename(model.EntryFile) {
		return nil, fmt.Errorf(
			"invalid model entry file",
		)
	}

	return &inferenceResources{
		Runtime: distribution,
		Model:   model,

		RuntimeDirectory: runtimeDir,
		ModelDirectory:   modelDir,

		ServerExecutable: filepath.Join(
			runtimeDir,
			server,
		),

		ModelFile: filepath.Join(
			modelDir,
			model.EntryFile,
		),
	}, nil
}
