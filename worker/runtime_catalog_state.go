package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type runtimeCatalogState struct {
	Sequence uint64 `json:"sequence"`
	SHA256   string `json:"sha256"`
}

var runtimeCatalogStateGate = make(chan struct{}, 1)

func acceptRuntimeCatalog(
	ctx context.Context,
	data []byte,
	dataDir string,
) error {
	catalog, err := verifyRuntimeCatalog(data)

	if err != nil {
		return err
	}

	var envelope struct {
		Payload   string `json:"payload"`
		Signature string `json:"signature"`
	}

	if err := json.Unmarshal(
		data, &envelope,
	); err != nil {
		return err
	}

	payload, err := base64.StdEncoding.DecodeString(
		envelope.Payload,
	)

	if err != nil {
		return err
	}

	digest := sha256.Sum256(payload)

	next := runtimeCatalogState{
		Sequence: catalog.Sequence,
		SHA256:   hex.EncodeToString(digest[:]),
	}

	select {
	case runtimeCatalogStateGate <- struct{}{}:
		defer func() {
			<-runtimeCatalogStateGate
		}()

	case <-ctx.Done():
		return ctx.Err()
	}

	directory := filepath.Join(
		dataDir,
		"runtimes",
		"catalogs",
		catalog.Channel,
	)

	if err := os.MkdirAll(
		directory, 0700,
	); err != nil {
		return err
	}

	statePath := filepath.Join(
		directory,
		"accepted.json",
	)

	file, err := os.Open(statePath)

	if err == nil {
		raw, readErr := io.ReadAll(
			io.LimitReader(file, 4097),
		)

		file.Close()

		if readErr != nil {
			return readErr
		}

		if len(raw) > 4096 {
			return fmt.Errorf(
				"catalog state exceeds limit",
			)
		}

		var current runtimeCatalogState

		if err := decodeStrictRuntimeJSON(
			raw, &current,
		); err != nil {
			return fmt.Errorf(
				"invalid persisted catalog state: %w",
				err,
			)
		}

		if current.Sequence == 0 ||
			!validArtifactHash(current.SHA256) {
			return fmt.Errorf(
				"invalid persisted catalog metadata",
			)
		}

		if next.Sequence < current.Sequence {
			return fmt.Errorf(
				"runtime catalog downgrade rejected",
			)
		}

		if next.Sequence == current.Sequence {
			if next.SHA256 != current.SHA256 {
				return fmt.Errorf(
					"conflicting runtime catalog sequence",
				)
			}

			return nil
		}

	} else if !os.IsNotExist(err) {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	raw, err := json.Marshal(next)

	if err != nil {
		return err
	}

	temporary, err := os.CreateTemp(
		directory,
		".catalog-state-",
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
		statePath,
	)
}
