package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type modelCatalogState struct {
	Sequence uint64 `json:"sequence"`
	SHA256   string `json:"sha256"`
}

var modelCatalogGate = make(chan struct{}, 1)

func modelCatalogStatePath(dataDir string) string {
	return filepath.Join(
		dataDir,
		"models",
		"catalogs",
		updateChannel,
		"accepted.json",
	)
}

func acceptModelCatalog(
	ctx context.Context,
	data []byte,
	dataDir string,
) error {
	catalog, err := verifyModelCatalog(data)

	if err != nil {
		return err
	}

	var envelope struct {
		Payload   string `json:"payload"`
		Signature string `json:"signature"`
	}

	if err := decodeModelJSON(
		data, &envelope,
	); err != nil {
		return err
	}

	payload, err := base64.StdEncoding.
		DecodeString(envelope.Payload)

	if err != nil {
		return err
	}

	digest := sha256.Sum256(payload)

	state := modelCatalogState{
		Sequence: catalog.Sequence,
		SHA256:   hex.EncodeToString(digest[:]),
	}

	select {
	case modelCatalogGate <- struct{}{}:
		defer func() {
			<-modelCatalogGate
		}()

	case <-ctx.Done():
		return ctx.Err()
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	destination := modelCatalogStatePath(dataDir)

	info, err := os.Lstat(destination)

	if err == nil {
		if !info.Mode().IsRegular() ||
			info.Size() <= 0 ||
			info.Size() > 4096 {
			return fmt.Errorf("invalid model catalog state file")
		}

		previousData, err := os.ReadFile(destination)

		if err != nil {
			return err
		}

		var previous modelCatalogState

		if err := decodeModelJSON(
			previousData, &previous,
		); err != nil {
			return err
		}

		if previous.Sequence == 0 ||
			previous.Sequence > (1<<63)-1 ||
			!validArtifactHash(previous.SHA256) {
			return fmt.Errorf("invalid accepted model catalog")
		}

		if state.Sequence < previous.Sequence {
			return fmt.Errorf("model catalog downgrade rejected")
		}

		if state.Sequence == previous.Sequence {
			if state.SHA256 != previous.SHA256 {
				return fmt.Errorf(
					"conflicting model catalog sequence",
				)
			}

			return nil
		}

	} else if !os.IsNotExist(err) {
		return err
	}

	directory := filepath.Dir(destination)

	if err := os.MkdirAll(
		directory, 0700,
	); err != nil {
		return err
	}

	temporary, err := os.CreateTemp(
		directory,
		".model-catalog-state-",
	)

	if err != nil {
		return err
	}

	defer os.Remove(temporary.Name())
	defer temporary.Close()

	if err := json.NewEncoder(
		temporary,
	).Encode(state); err != nil {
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
