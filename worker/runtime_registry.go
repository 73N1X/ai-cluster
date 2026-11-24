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

	registry := activeRuntimeRegistry{
		RuntimeID: runtimeID,
		Catalog:   json.RawMessage(data),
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

func loadRuntimeRegistry(
	ctx context.Context,
	dataDir string,
) (*protocol.RuntimeDistribution, string, error) {
	path := runtimeRegistryPath(dataDir)

	info, err := os.Lstat(path)

	if err != nil {
		return nil, "", err
	}

	if !info.Mode().IsRegular() ||
		info.Size() <= 0 ||
		info.Size() > maxRuntimeRegistryBytes {
		return nil, "", fmt.Errorf(
			"invalid runtime registry file",
		)
	}

	file, err := os.Open(path)

	if err != nil {
		return nil, "", err
	}

	defer file.Close()

	data, err := io.ReadAll(
		io.LimitReader(
			file,
			maxRuntimeRegistryBytes+1,
		),
	)

	if err != nil {
		return nil, "", err
	}

	if len(data) > maxRuntimeRegistryBytes {
		return nil, "", fmt.Errorf(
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
			return nil, "", fmt.Errorf(
				"invalid runtime registry",
			)
		}

		registry.RuntimeID =
			legacy.Runtimes[0].ID

		registry.Catalog =
			json.RawMessage(data)
	}

	catalog, err := verifyRuntimeCatalog(
		registry.Catalog,
	)

	if err != nil {
		return nil, "", err
	}

	distribution, err := findRuntimeDistribution(
		catalog,
		registry.RuntimeID,
	)

	if err != nil {
		return nil, "", err
	}

	if err := acceptRuntimeCatalog(
		ctx,
		registry.Catalog,
		dataDir,
	); err != nil {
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
