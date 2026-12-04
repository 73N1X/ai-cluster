package main

import (
	"ai-cluster/internal/runtimecatalog"
	"ai-cluster/protocol"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"fmt"
)

const maxRuntimeCatalogBytes = runtimecatalog.MaxCatalogBytes

func safeRuntimeFilename(name string) bool {
	return runtimecatalog.SafeFilename(name)
}

func validArtifactHash(value string) bool {
	return runtimecatalog.ValidArtifactHash(value)
}

func decodeStrictRuntimeJSON(
	data []byte,
	destination any,
) error {
	return runtimecatalog.DecodeStrictJSON(
		data,
		destination,
	)
}

func verifyRuntimeCatalog(
	data []byte,
) (*protocol.RuntimeCatalog, error) {
	block, _ := pem.Decode(updatePublicKey)

	if block == nil {
		return nil, fmt.Errorf("invalid public key")
	}

	parsed, err := x509.ParsePKIXPublicKey(
		block.Bytes,
	)

	if err != nil {
		return nil, err
	}

	key, ok := parsed.(ed25519.PublicKey)

	if !ok {
		return nil, fmt.Errorf(
			"invalid Ed25519 key",
		)
	}

	return verifyRuntimeCatalogWithKey(
		data, key,
	)
}

func verifyRuntimeCatalogWithKey(
	data []byte,
	publicKey ed25519.PublicKey,
) (*protocol.RuntimeCatalog, error) {
	return runtimecatalog.Verify(
		data,
		publicKey,
		updateChannel,
	)
}

func validateRuntimeCatalog(
	catalog *protocol.RuntimeCatalog,
) error {
	return runtimecatalog.ValidateCatalog(
		catalog,
		updateChannel,
	)
}

func validateRuntimeDistribution(
	distribution *protocol.RuntimeDistribution,
) error {
	return runtimecatalog.ValidateDistribution(
		distribution,
	)
}
