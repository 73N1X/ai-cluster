package main

import (
	"ai-cluster/internal/modelcatalog"
	"ai-cluster/internal/trust"
	"ai-cluster/protocol"
	"fmt"
	"io"
	"log"
	"os"
)

var masterModelCatalog *protocol.ModelCatalog

func initMasterModelCatalog() error {
	path := os.Getenv("CLUSTER_MODEL_CATALOG")

	if path == "" {
		log.Print("Model catalog not configured")
		return nil
	}

	channel := os.Getenv("CLUSTER_CHANNEL")

	if channel != "dev" &&
		channel != "stable" {
		return fmt.Errorf(
			"invalid model catalog channel",
		)
	}

	file, err := os.Open(path)

	if err != nil {
		return err
	}

	defer file.Close()

	data, err := io.ReadAll(
		io.LimitReader(
			file,
			modelcatalog.MaxCatalogBytes+1,
		),
	)

	if err != nil {
		return err
	}

	if len(data) >
		modelcatalog.MaxCatalogBytes {
		return fmt.Errorf(
			"model catalog exceeds size limit",
		)
	}

	key, err := trust.PublicKey()

	if err != nil {
		return err
	}

	catalog, err := modelcatalog.Verify(
		data, key, channel,
	)

	if err != nil {
		return err
	}

	masterModelCatalog = catalog

	log.Printf(
		"Model catalog loaded: sequence=%d | channel=%s | models=%d",
		catalog.Sequence,
		catalog.Channel,
		len(catalog.Models),
	)

	for _, model := range catalog.Models {
		log.Printf(
			"Authorized model: %s | bytes=%d | quantization=%s",
			model.ID,
			model.DownloadBytes,
			model.Quantization,
		)
	}

	return nil
}

func masterModelDistribution(
	id string,
) *protocol.ModelDistribution {
	model, err := modelcatalog.FindDistribution(
		masterModelCatalog, id,
	)

	if err != nil {
		return nil
	}

	return model
}
