package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"runtime"
	"strings"
	"testing"
)

func TestUpdateManifest(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	der, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}

	original := updatePublicKey

	updatePublicKey = pem.EncodeToMemory(&pem.Block{
		Type:  "PUBLIC KEY",
		Bytes: der,
	})

	defer func() {
		updatePublicKey = original
	}()

	manifest := UpdateManifest{
		Schema:   1,
		Version:  "0.4.3-dev",
		Sequence: 3,
		Channel:  updateChannel,
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		Filename: "cluster-worker-0.4.3-dev.exe",
		Size:     1024,
		SHA256:   strings.Repeat("a", 64),
	}

	sign := func(m UpdateManifest) []byte {
		payload, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}

		data, err := json.Marshal(map[string]string{
			"payload": base64.StdEncoding.EncodeToString(payload),
			"signature": base64.StdEncoding.EncodeToString(
				ed25519.Sign(private, payload),
			),
		})

		if err != nil {
			t.Fatal(err)
		}

		return data
	}

	t.Run("ValidSignature", func(t *testing.T) {
		if _, err := verifyUpdateManifest(sign(manifest)); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("TamperedPayload", func(t *testing.T) {
		var envelope map[string]string
		json.Unmarshal(sign(manifest), &envelope)

		envelope["payload"] = base64.StdEncoding.EncodeToString(
			[]byte(`{"sequence":999}`),
		)

		data, _ := json.Marshal(envelope)

		if _, err := verifyUpdateManifest(data); err == nil {
			t.Fatal("Tampered payload accepted")
		}
	})

	t.Run("InvalidSignature", func(t *testing.T) {
		var envelope map[string]string
		json.Unmarshal(sign(manifest), &envelope)

		envelope["signature"] = base64.StdEncoding.EncodeToString(
			make([]byte, ed25519.SignatureSize),
		)

		data, _ := json.Marshal(envelope)

		if _, err := verifyUpdateManifest(data); err == nil {
			t.Fatal("Invalid signature accepted")
		}
	})

	tests := []struct {
		name string
		edit func(*UpdateManifest)
	}{
		{"WrongChannel", func(m *UpdateManifest) {
			m.Channel = "invalid"
		}},
		{"WrongPlatform", func(m *UpdateManifest) {
			m.OS = "invalid"
		}},
		{"WrongArchitecture", func(m *UpdateManifest) {
			m.Arch = "invalid"
		}},
		{"InvalidFilename", func(m *UpdateManifest) {
			m.Filename = "../../malicious.exe"
		}},
		{"InvalidHash", func(m *UpdateManifest) {
			m.SHA256 = "invalid"
		}},
		{"OversizedBinary", func(m *UpdateManifest) {
			m.Size = 1024 * 1024 * 1024
		}},
		{"InvalidSequence", func(m *UpdateManifest) {
			m.Sequence = 0
		}},
		{"InvalidVersion", func(m *UpdateManifest) {
			m.Version = "invalid"
		}},
		{"InvalidSchema", func(m *UpdateManifest) {
			m.Schema = 999
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := manifest
			tc.edit(&m)

			if _, err := verifyUpdateManifest(sign(m)); err == nil {
				t.Fatal("Invalid manifest accepted")
			}
		})
	}
}
