package desktopupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestSignedDesktopDownload(t *testing.T) {

	public, private, err :=
		ed25519.GenerateKey(rand.Reader)

	if err != nil {
		t.Fatal(err)
	}

	binary := []byte("verified desktop test binary")
	digest := sha256.Sum256(binary)

	manifest := Manifest{
		Schema:    1,
		Component: "desktop",
		Version:   "0.1.3",
		Sequence:  3,
		Channel:   "stable",
		OS:        "windows",
		Arch:      "amd64",
		Filename:  "inferion-desktop-0.1.3.exe",
		Size:      int64(len(binary)),
		SHA256:    hex.EncodeToString(digest[:]),
		PublishedAt: time.Now().UTC().
			Format(time.RFC3339Nano),
	}

	payload, err := json.Marshal(manifest)

	if err != nil {
		t.Fatal(err)
	}

	raw, err := json.Marshal(map[string]string{
		"payload": base64.StdEncoding.
			EncodeToString(payload),

		"signature": base64.StdEncoding.
			EncodeToString(
				ed25519.Sign(private, payload),
			),
	})

	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name   string
		served []byte
		valid  bool
	}{
		{
			"valid",
			binary,
			true,
		},
		{
			"invalid digest",
			make([]byte, len(binary)),
			false,
		},
		{
			"truncated",
			binary[:len(binary)-1],
			false,
		},
	} {

		t.Run(tc.name, func(t *testing.T) {

			server := httptest.NewServer(
				http.HandlerFunc(func(
					w http.ResponseWriter,
					r *http.Request,
				) {

					switch r.URL.Path {

					case "/manifest.json":
						_, _ = w.Write(raw)

					case "/" + manifest.Filename:
						_, _ = w.Write(tc.served)

					default:
						http.NotFound(w, r)
					}
				}),
			)

			defer server.Close()

			root := t.TempDir()

			var received int64

			pending, err := stage(
				context.Background(),
				server.Client(),
				server.URL,
				root,
				2,
				public,
				func(n, total int64) {
					received = n
				},
			)

			if !tc.valid {

				if err == nil || pending != nil {
					t.Fatal("Invalid download accepted")
				}

				entries, err := os.ReadDir(root)

				if err != nil || len(entries) != 0 {
					t.Fatal("Failed download left ready files")
				}

				return
			}

			if err != nil || pending == nil {
				t.Fatalf("Valid download failed: %v", err)
			}

			if received != manifest.Size {
				t.Fatal("Incorrect progress")
			}

			recovered, err := FindPending(root, 2, public)

			if err != nil || recovered == nil ||
				recovered.Manifest.Sequence != 3 {

				t.Fatal("Pending release recovery failed")
			}

			newer, err := FindPending(root, 3, public)

			if err != nil || newer != nil {
				t.Fatal("Installed sequence accepted")
			}

			wrongKey, _, err :=
				ed25519.GenerateKey(rand.Reader)

			if err != nil {
				t.Fatal(err)
			}

			if _, err := VerifyManifest(
				raw, wrongKey,
			); err == nil {

				t.Fatal("Wrong signing key accepted")
			}

			if err := os.WriteFile(
				pending.Binary, []byte("tampered"), 0600,
			); err != nil {
				t.Fatal(err)
			}

			recovered, err = FindPending(root, 2, public)

			if err != nil || recovered != nil {
				t.Fatal("Tampered staged binary accepted")
			}
		})
	}
}
