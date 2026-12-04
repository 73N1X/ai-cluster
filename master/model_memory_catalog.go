package main

import (
	"ai-cluster/internal/modelmemorycatalog"
	"ai-cluster/internal/trust"
	"ai-cluster/protocol"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"time"
)

var masterMemoryCatalog *protocol.ModelMemoryCatalog

var masterMemoryCatalogState modelmemorycatalog.State

func initMasterMemoryCatalog() error {

	path := os.Getenv(
		"CLUSTER_MODEL_MEMORY_CATALOG",
	)

	if path == "" {

		log.Print("Model memory catalog not configured")

		return nil
	}

	statePath := os.Getenv(
		"CLUSTER_MODEL_MEMORY_STATE",
	)

	if statePath == "" ||
		masterModelCatalog == nil {

		return fmt.Errorf(
			"missing memory catalog state or model catalog",
		)
	}

	file, err := os.Open(path)

	if err != nil {
		return err
	}

	defer file.Close()

	raw, err := io.ReadAll(
		io.LimitReader(
			file,
			modelmemorycatalog.MaxCatalogBytes+1,
		),
	)

	if err != nil {
		return err
	}

	key, err := trust.PublicKey()

	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)

	defer cancel()

	catalog, state, err :=
		modelmemorycatalog.Accept(
			ctx,
			statePath,
			raw,
			key,
			os.Getenv("CLUSTER_CHANNEL"),
			masterModelCatalog,
			os.Rename,
		)

	if err != nil {
		return err
	}

	masterMemoryCatalog = catalog
	masterMemoryCatalogState = state

	log.Printf(
		"Memory catalog loaded: sequence=%d | profiles=%d | sha256=%s",
		state.Sequence,
		len(catalog.Profiles),
		state.SHA256,
	)

	return nil
}
