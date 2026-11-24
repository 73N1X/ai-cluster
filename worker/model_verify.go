package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"os"
	"path/filepath"
)

func verifyInstalledModel(
	ctx context.Context,
	directory string,
	model protocol.ModelDistribution,
) error {
	if err := validateModelDistribution(model); err != nil {
		return err
	}

	info, err := os.Lstat(directory)

	if err != nil {
		return err
	}

	if !info.IsDir() ||
		info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("invalid model directory")
	}

	entries, err := os.ReadDir(directory)

	if err != nil {
		return err
	}

	if len(entries) != len(model.Files) {
		return fmt.Errorf(
			"unexpected model file inventory",
		)
	}

	expected := make(
		map[string]protocol.ModelArtifact,
	)

	for _, artifact := range model.Files {
		expected[artifact.Filename] = artifact
	}

	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}

		artifact, ok := expected[entry.Name()]

		if !ok {
			return fmt.Errorf(
				"unexpected model file: %s",
				entry.Name(),
			)
		}

		path := filepath.Join(
			directory,
			artifact.Filename,
		)

		if err := verifyArtifactFile(
			ctx,
			path,
			artifact.Size,
			artifact.SHA256,
		); err != nil {
			return fmt.Errorf(
				"model integrity verification: %w",
				err,
			)
		}

		if _, err := readGGUFHeader(path); err != nil {
			return fmt.Errorf(
				"GGUF header verification: %w",
				err,
			)
		}
	}

	return nil
}
