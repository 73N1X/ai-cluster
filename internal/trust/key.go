package trust

import (
	"crypto/ed25519"
	"crypto/x509"
	_ "embed"
	"encoding/pem"
	"fmt"
)

//go:embed public.pem
var publicPEM []byte

func PublicKey() (ed25519.PublicKey, error) {
	block, _ := pem.Decode(publicPEM)

	if block == nil {
		return nil, fmt.Errorf(
			"invalid embedded public key",
		)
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
			"unexpected public key type",
		)
	}

	return key, nil
}

func PublicPEM() []byte {
	return append([]byte(nil), publicPEM...)
}
