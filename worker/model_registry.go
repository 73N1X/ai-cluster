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

type modelRegistryRecord struct {
	ModelID string          `json:"model_id"`
	Catalog json.RawMessage `json:"catalog"`
}

const maxModelRegistryBytes = maxModelCatalogBytes + 4096

func modelRegistryDirectory(dataDir string) string {
	return filepath.Join(
		dataDir,
		"models",
		"registry",
		updateChannel,
	)
}

func persistModelRegistry(
	ctx context.Context,
	dataDir string,
	data []byte,
	modelID string,
) error {
	catalog, err := verifyModelCatalog(data)

	if err != nil {
		return err
	}

	model, err := findModelDistribution(
		catalog, modelID,
	)

	if err != nil {
		return err
	}

	if !safeRuntimeFilename(model.ID) {
		return fmt.Errorf("unsafe model registry ID")
	}

	if err := acceptModelCatalog(
		ctx, data, dataDir,
	); err != nil {
		return err
	}

	record := modelRegistryRecord{
		ModelID: model.ID,
		Catalog: json.RawMessage(data),
	}

	raw, err := json.Marshal(record)

	if err != nil {
		return err
	}

	if len(raw) > maxModelRegistryBytes {
		return fmt.Errorf("model registry exceeds limit")
	}

	directory := modelRegistryDirectory(dataDir)

	if err := os.MkdirAll(
		directory, 0700,
	); err != nil {
		return err
	}

	destination := filepath.Join(
		directory,
		model.ID+".json",
	)

	temporary, err := os.CreateTemp(
		directory,
		".model-registry-",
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

func loadModelRegistry(
	ctx context.Context,
	dataDir string,
	modelID string,
) (*protocol.ModelDistribution, uint64, error) {
	if !modelIDPattern.MatchString(modelID) ||
		!safeRuntimeFilename(modelID) {
		return nil, 0, fmt.Errorf("invalid model ID")
	}

	path := filepath.Join(
		modelRegistryDirectory(dataDir),
		modelID+".json",
	)

	info, err := os.Lstat(path)

	if err != nil {
		return nil, 0, err
	}

	if !info.Mode().IsRegular() ||
		info.Size() <= 0 ||
		info.Size() > maxModelRegistryBytes {
		return nil, 0, fmt.Errorf(
			"invalid model registry file",
		)
	}

	file, err := os.Open(path)

	if err != nil {
		return nil, 0, err
	}

	defer file.Close()

	data, err := io.ReadAll(
		io.LimitReader(
			file,
			maxModelRegistryBytes+1,
		),
	)

	if err != nil {
		return nil, 0, err
	}

	if len(data) > maxModelRegistryBytes {
		return nil, 0, fmt.Errorf(
			"model registry exceeds limit",
		)
	}

	var record modelRegistryRecord

	if err := decodeModelJSON(
		data, &record,
	); err != nil {
		return nil, 0, err
	}

	if record.ModelID != modelID {
		return nil, 0, fmt.Errorf(
			"model registry identity mismatch",
		)
	}

	catalog, err := verifyModelCatalog(
		record.Catalog,
	)

	if err != nil {
		return nil, 0, err
	}

	model, err := findModelDistribution(
		catalog, modelID,
	)

	if err != nil {
		return nil, 0, err
	}

	if err := acceptModelCatalog(
		ctx,
		record.Catalog,
		dataDir,
	); err != nil {
		return nil, 0, err
	}

	return model, catalog.Sequence, nil
}
