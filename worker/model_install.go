package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
)

var modelInstallGate = make(chan struct{}, 1)

type modelArtifactDownloader func(
	context.Context,
	protocol.ModelDistribution,
	protocol.ModelArtifact,
	string,
) (string, error)

func installedModelDirectory(
	dataDir string,
	model protocol.ModelDistribution,
) string {
	return filepath.Join(
		dataDir,
		"models",
		"installed",
		model.ID,
		model.Revision,
	)
}

func installModel(
	ctx context.Context,
	dataDir string,
	model protocol.ModelDistribution,
) (string, error) {
	return installModelWithDownloader(
		ctx,
		dataDir,
		model,
		downloadModelArtifact,
	)
}

func installModelWithDownloader(
	ctx context.Context,
	dataDir string,
	model protocol.ModelDistribution,
	download modelArtifactDownloader,
) (string, error) {
	if err := validateModelDistribution(model); err != nil {
		return "", err
	}

	if !safeRuntimeFilename(model.ID) {
		return "", fmt.Errorf(
			"unsafe model directory name",
		)
	}

	select {
	case modelInstallGate <- struct{}{}:
		defer func() {
			<-modelInstallGate
		}()

	case <-ctx.Done():
		return "", ctx.Err()
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	destination := installedModelDirectory(
		dataDir, model,
	)

	if _, err := os.Lstat(destination); err == nil {
		if err := verifyInstalledModel(
			ctx,
			destination,
			model,
		); err != nil {
			return "", fmt.Errorf(
				"existing model installation invalid: %w",
				err,
			)
		}

		log.Printf(
			"Reusing verified model: %s",
			model.ID,
		)

		return destination, nil

	} else if !os.IsNotExist(err) {
		return "", err
	}

	parent := filepath.Dir(destination)

	if err := os.MkdirAll(
		parent, 0700,
	); err != nil {
		return "", err
	}

	staging, err := os.MkdirTemp(
		parent,
		".model-staging-",
	)

	if err != nil {
		return "", err
	}

	defer os.RemoveAll(staging)

	free, _, err := diskSpace(parent)

	if err != nil {
		return "", err
	}

	// Preserve some operating space.
	// Each downloader separately checks the bytes
	// remaining in its partial artifact.
	if free < uint64(
		model.RequiredDiskBytes-model.DownloadBytes,
	) {
		return "", fmt.Errorf(
			"insufficient model storage reserve",
		)
	}

	for index, artifact := range model.Files {
		if err := ctx.Err(); err != nil {
			return "", err
		}

		log.Printf(
			"Model %s: preparing artifact %d/%d: %s",
			model.ID,
			index+1,
			len(model.Files),
			artifact.Filename,
		)

		cached, err := download(
			ctx,
			model,
			artifact,
			dataDir,
		)

		if err != nil {
			return "", err
		}

		if err := verifyArtifactFile(
			ctx,
			cached,
			artifact.Size,
			artifact.SHA256,
		); err != nil {
			return "", err
		}

		if _, err := readGGUFHeader(cached); err != nil {
			return "", err
		}

		target := filepath.Join(
			staging,
			artifact.Filename,
		)

		if err := os.Link(
			cached, target,
		); err != nil {
			log.Printf(
				"Model hard link unavailable; using verified copy: %s",
				artifact.Filename,
			)

			spec := artifactSpec{
				Filename:  artifact.Filename,
				SHA256:    artifact.SHA256,
				Size:      artifact.Size,
				Extension: ".gguf",
				MaxBytes:  maxModelArtifactBytes,
			}

			if err := importVerifiedArtifact(
				ctx, cached, target, spec,
			); err != nil {
				return "", fmt.Errorf(
					"model copy failed: %w", err,
				)
			}
		}

		log.Printf(
			"Model artifact verified and staged: %s",
			artifact.Filename,
		)
	}

	if err := verifyInstalledModel(
		ctx, staging, model,
	); err != nil {
		return "", err
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	if _, err := os.Lstat(destination); err == nil {
		return "", fmt.Errorf(
			"model destination already exists",
		)
	} else if !os.IsNotExist(err) {
		return "", err
	}

	if err := os.Rename(
		staging, destination,
	); err != nil {
		return "", err
	}

	log.Printf(
		"Model installation completed: %s",
		model.ID,
	)

	return destination, nil
}
