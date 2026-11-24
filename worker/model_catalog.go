package main

import (
	"ai-cluster/internal/modelcatalog"
	"ai-cluster/internal/trust"
	"ai-cluster/protocol"
)

const maxModelCatalogBytes = modelcatalog.MaxCatalogBytes

const modelCatalogDomain = "AICluster/ModelCatalog/v1\x00"

var modelIDPattern = modelcatalog.IDPattern

func decodeModelJSON(
	data []byte,
	destination any,
) error {
	return modelcatalog.DecodeJSON(
		data, destination,
	)
}

func verifyModelCatalog(
	data []byte,
) (*protocol.ModelCatalog, error) {
	key, err := trust.PublicKey()

	if err != nil {
		return nil, err
	}

	return modelcatalog.Verify(
		data,
		key,
		updateChannel,
	)
}

func validateModelCatalog(
	catalog *protocol.ModelCatalog,
) error {
	return modelcatalog.ValidateCatalog(
		catalog,
		updateChannel,
	)
}

func validModelFilename(name string) bool {
	return modelcatalog.ValidFilename(name)
}

func validateModelDistribution(
	model protocol.ModelDistribution,
) error {
	return modelcatalog.ValidateDistribution(model)
}

func findModelDistribution(
	catalog *protocol.ModelCatalog,
	modelID string,
) (*protocol.ModelDistribution, error) {
	return modelcatalog.FindDistribution(
		catalog, modelID,
	)
}
