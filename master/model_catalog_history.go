package main

import (
	"ai-cluster/internal/modelcatalog"
	"ai-cluster/internal/trust"
	"ai-cluster/protocol"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
)

func compatibleModelDistribution(
	previous *protocol.ModelCatalog,
	current *protocol.ModelCatalog,
	modelID string,
) (*protocol.ModelDistribution, error) {

	if previous == nil || current == nil ||
		previous.Sequence == 0 ||
		previous.Sequence > current.Sequence ||
		previous.Channel != current.Channel {
		return nil, fmt.Errorf("incompatible model catalog history")
	}

	oldModel, err := modelcatalog.FindDistribution(
		previous, modelID,
	)
	if err != nil {
		return nil, err
	}

	newModel, err := modelcatalog.FindDistribution(
		current, modelID,
	)
	if err != nil {
		return nil, err
	}

	if !reflect.DeepEqual(*oldModel, *newModel) {
		return nil, fmt.Errorf(
			"historical model distribution changed",
		)
	}

	return newModel, nil
}

func modelResultDistribution(
	modelID string,
	sequence uint64,
) (*protocol.ModelDistribution, error) {

	current := masterModelCatalog

	if current == nil ||
		sequence == 0 ||
		sequence > current.Sequence {
		return nil, fmt.Errorf(
			"authorized model catalog unavailable",
		)
	}

	if sequence == current.Sequence {
		return modelcatalog.FindDistribution(
			current, modelID,
		)
	}

	root := os.Getenv("CLUSTER_MODEL_CATALOG_HISTORY")

	if root == "" {
		return nil, fmt.Errorf(
			"model catalog history not configured",
		)
	}

	if current.Channel != "dev" &&
		current.Channel != "stable" {
		return nil, fmt.Errorf("invalid catalog channel")
	}

	path := filepath.Join(
		root,
		current.Channel,
		fmt.Sprintf("%d.signed.json", sequence),
	)

	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}

	if !info.Mode().IsRegular() ||
		info.Size() <= 0 ||
		info.Size() > modelcatalog.MaxCatalogBytes {
		return nil, fmt.Errorf(
			"invalid historical model catalog file",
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
			modelcatalog.MaxCatalogBytes+1,
		),
	)
	if err != nil {
		return nil, err
	}

	key, err := trust.PublicKey()
	if err != nil {
		return nil, err
	}

	previous, err := modelcatalog.Verify(
		data, key, current.Channel,
	)
	if err != nil {
		return nil, err
	}

	if previous.Sequence != sequence {
		return nil, fmt.Errorf(
			"historical model catalog sequence mismatch",
		)
	}

	return compatibleModelDistribution(
		previous,
		current,
		modelID,
	)
}
