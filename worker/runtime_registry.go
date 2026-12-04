package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type activeRuntimeRegistry struct {
	InstalledRuntimeIDs []string `json:"installed_runtime_ids,omitempty"`

	RuntimeID string          `json:"runtime_id"`
	Catalog   json.RawMessage `json:"catalog"`
}

const maxRuntimeRegistryBytes = maxRuntimeCatalogBytes + 4096

func runtimeRegistryPath(dataDir string) string {
	return filepath.Join(
		dataDir,
		"runtimes",
		"active-catalog.json",
	)
}

func persistRuntimeRegistry(
	ctx context.Context,
	dataDir string,
	data []byte,
	runtimeID string,
) error {
	catalog, err := verifyRuntimeCatalog(data)

	if err != nil {
		return err
	}

	if _, err := findRuntimeDistribution(
		catalog,
		runtimeID,
	); err != nil {
		return err
	}

	if err := acceptRuntimeCatalog(
		ctx,
		data,
		dataDir,
	); err != nil {
		return err
	}

	var previousIDs []string
	previousActiveID := ""

	previous, err := readRuntimeRegistry(dataDir)

	if err == nil {

		previousCatalog, err := verifyRuntimeCatalog(
			previous.Catalog,
		)

		if err != nil {
			return fmt.Errorf(
				"previous runtime registry signature invalid: %w",
				err,
			)
		}

		previousActiveID = previous.RuntimeID

		candidates := append(
			[]string{previous.RuntimeID},
			previous.InstalledRuntimeIDs...,
		)

		for _, id := range candidates {

			if _, err := findRuntimeDistribution(
				previousCatalog,
				id,
			); err == nil {

				previousIDs = append(previousIDs, id)
			}
		}

	} else if !os.IsNotExist(err) {
		return err
	}

	installed, err := reconcileInstalledRuntimeIDs(
		catalog,
		previousIDs,
		runtimeID,
	)

	if err != nil {
		return err
	}

	activeID := runtimeID

	newDistribution, err := findRuntimeDistribution(
		catalog, runtimeID,
	)

	if err != nil {
		return err
	}

	if newDistribution.Backend == "Vulkan" &&
		previousActiveID != "" {

		previousDistribution, previousErr :=
			findRuntimeDistribution(
				catalog,
				previousActiveID,
			)

		if previousErr == nil &&
			previousDistribution.Backend == "CUDA" {

			for _, id := range installed {
				if id == previousActiveID {
					activeID = previousActiveID
					break
				}
			}
		}
	}

	registry := activeRuntimeRegistry{
		RuntimeID:           activeID,
		Catalog:             json.RawMessage(data),
		InstalledRuntimeIDs: installed,
	}

	raw, err := json.Marshal(registry)

	if err != nil {
		return err
	}

	if len(raw) > maxRuntimeRegistryBytes {
		return fmt.Errorf(
			"runtime registry exceeds size limit",
		)
	}

	destination := runtimeRegistryPath(dataDir)
	directory := filepath.Dir(destination)

	if err := os.MkdirAll(
		directory, 0700,
	); err != nil {
		return err
	}

	temporary, err := os.CreateTemp(
		directory,
		".runtime-registry-",
	)

	if err != nil {
		return err
	}

	defer os.Remove(temporary.Name())
	defer temporary.Close()

	if _, err := temporary.Write(raw); err != nil {
		return err
	}

	if err := temporary.Sync(); err != nil {
		return err
	}

	if err := temporary.Close(); err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	return replaceRuntimeCatalogState(
		temporary.Name(),
		destination,
	)
}

func readRuntimeRegistry(
	dataDir string,
) (*activeRuntimeRegistry, error) {
	path := runtimeRegistryPath(dataDir)

	info, err := os.Lstat(path)

	if err != nil {
		return nil, err
	}

	if !info.Mode().IsRegular() ||
		info.Size() <= 0 ||
		info.Size() > maxRuntimeRegistryBytes {
		return nil, fmt.Errorf(
			"invalid runtime registry file",
		)
	}

	file, err := os.Open(path)

	if err != nil {
		return nil, err
	}

	defer file.Close()

	data, err := io.ReadAll(
		io.LimitReader(
			file,
			maxRuntimeRegistryBytes+1,
		),
	)

	if err != nil {
		return nil, err
	}

	if len(data) > maxRuntimeRegistryBytes {
		return nil, fmt.Errorf(
			"runtime registry exceeds size limit",
		)
	}

	var registry activeRuntimeRegistry

	err = decodeStrictRuntimeJSON(
		data,
		&registry,
	)

	if err != nil {
		// Compatibility with the original
		// single-distribution registry format.
		legacy, legacyErr :=
			verifyRuntimeCatalog(data)

		if legacyErr != nil ||
			len(legacy.Runtimes) != 1 {
			return nil, fmt.Errorf(
				"invalid runtime registry",
			)
		}

		registry.RuntimeID =
			legacy.Runtimes[0].ID

		registry.Catalog =
			json.RawMessage(data)
	}

	return &registry, nil
}

func loadRuntimeRegistry(
	ctx context.Context,
	dataDir string,
) (*protocol.RuntimeDistribution, string, error) {

	return loadInstalledRuntimeRegistry(
		ctx,
		dataDir,
		"",
	)
}
