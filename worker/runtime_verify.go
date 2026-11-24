package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func verifyInstalledRuntime(
	ctx context.Context,
	directory string,
	distribution *protocol.RuntimeDistribution,
) error {
	info, err := os.Lstat(directory)

	if err != nil {
		return err
	}

	if !info.IsDir() ||
		info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("unsafe runtime directory")
	}

	expected := make(map[string]protocol.RuntimeFile)

	for _, p := range distribution.Packages {
		for _, file := range p.Files {
			if !safeRuntimeFilename(file.Path) {
				return fmt.Errorf("unsafe runtime filename")
			}

			key := strings.ToLower(file.Path)

			if _, exists := expected[key]; exists {
				return fmt.Errorf("duplicate runtime inventory")
			}

			expected[key] = file
		}
	}

	entries, err := os.ReadDir(directory)

	if err != nil {
		return err
	}

	if len(entries) != len(expected) {
		return fmt.Errorf("installed runtime inventory mismatch")
	}

	seen := make(map[string]bool)

	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}

		key := strings.ToLower(entry.Name())

		file, exists := expected[key]

		if !exists ||
			seen[key] ||
			entry.Name() != file.Path ||
			!entry.Type().IsRegular() {
			return fmt.Errorf(
				"unexpected installed runtime file: %s",
				entry.Name(),
			)
		}

		seen[key] = true

		if err := verifyArtifactFile(
			ctx,
			filepath.Join(directory, file.Path),
			file.Size,
			file.SHA256,
		); err != nil {
			return fmt.Errorf(
				"%s: %w",
				file.Path, err,
			)
		}
	}

	return nil
}
