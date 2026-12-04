package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestPublishedStableManifest(t *testing.T) {

	raw, err := os.ReadFile(
		os.Getenv("STABLE_MANIFEST_FIXTURE"),
	)

	if err != nil {
		t.Fatal(err)
	}

	key, err := stableSigningKey()

	if err != nil {
		t.Fatal(err)
	}

	manifest, err := verifyStableRelease(
		raw, key, "worker",
	)

	if err != nil {
		t.Fatal(err)
	}

	if manifest.Version != "0.8.12" ||
		manifest.Sequence != 3 {

		t.Fatal("published Stable release changed")
	}

	if _, err := verifyStableRelease(
		raw, key, "desktop",
	); err == nil {

		t.Fatal("Worker manifest accepted as Desktop")
	}

	wrongKey, _, err :=
		ed25519.GenerateKey(rand.Reader)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := verifyStableRelease(
		raw, wrongKey, "worker",
	); err == nil {

		t.Fatal("invalid signature accepted")
	}
}

func TestStableDesktopManifest(t *testing.T) {

	key, privateKey, err :=
		ed25519.GenerateKey(rand.Reader)

	if err != nil {
		t.Fatal(err)
	}

	valid := stableReleaseManifest{
		Schema:      1,
		Component:   "desktop",
		Version:     "0.1.2",
		Sequence:    2,
		Channel:     "stable",
		OS:          "windows",
		Arch:        "amd64",
		Filename:    "inferion-desktop-0.1.2.exe",
		Size:        1024,
		SHA256:      strings.Repeat("ab", 32),
		PublishedAt: "2026-11-26T00:00:00Z",
	}

	fixture := func(
		manifest stableReleaseManifest,
	) []byte {

		payload, err := json.Marshal(manifest)

		if err != nil {
			t.Fatal(err)
		}

		raw, err := json.Marshal(
			map[string]string{
				"payload": base64.StdEncoding.
					EncodeToString(payload),

				"signature": base64.StdEncoding.
					EncodeToString(
						ed25519.Sign(privateKey, payload),
					),
			},
		)

		if err != nil {
			t.Fatal(err)
		}

		return raw
	}

	if _, err := verifyStableRelease(
		fixture(valid), key, "desktop",
	); err != nil {

		t.Fatal(err)
	}

	for _, change := range []func(*stableReleaseManifest){
		func(m *stableReleaseManifest) {
			m.Channel = "dev"
		},
		func(m *stableReleaseManifest) {
			m.Component = "worker"
		},
		func(m *stableReleaseManifest) {
			m.Sequence = 0
		},
		func(m *stableReleaseManifest) {
			m.Filename = "../other.exe"
		},
		func(m *stableReleaseManifest) {
			m.SHA256 = "invalid"
		},
		func(m *stableReleaseManifest) {
			m.Version = "0.1.2-dev"
		},
	} {

		invalid := valid
		change(&invalid)

		if _, err := verifyStableRelease(
			fixture(invalid), key, "desktop",
		); err == nil {

			t.Fatal("invalid Desktop release accepted")
		}
	}
}
