package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
)

func TestResumeInterruptedUpdate(t *testing.T) {
	data := bytes.Repeat([]byte("InferionStable"), 8192)
	split := len(data) / 2

	digest := sha256.Sum256(data)

	manifest := &UpdateManifest{
		Sequence: 10,
		Size:     int64(len(data)),
		SHA256:   fmt.Sprintf("%x", digest),
	}

	var requests atomic.Int32

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempt := requests.Add(1)

			if attempt == 1 {
				w.Header().Set(
					"Content-Length",
					fmt.Sprint(len(data)),
				)

				w.Write(data[:split])
				return
			}

			expected := fmt.Sprintf("bytes=%d-", split)

			if r.Header.Get("Range") != expected {
				t.Errorf(
					"Unexpected Range: %s",
					r.Header.Get("Range"),
				)

				w.WriteHeader(400)
				return
			}

			w.Header().Set(
				"Content-Range",
				fmt.Sprintf(
					"bytes %d-%d/%d",
					split, len(data)-1, len(data),
				),
			)

			w.Header().Set(
				"Content-Length",
				fmt.Sprint(len(data)-split),
			)

			w.WriteHeader(http.StatusPartialContent)
			w.Write(data[split:])
		}),
	)

	defer server.Close()

	dir := t.TempDir()

	_, err := downloadUpdateFrom(
		context.Background(),
		manifest, dir, server.URL, server.Client(),
	)

	if err == nil {
		t.Fatal("Interrupted download unexpectedly succeeded")
	}

	info, err := os.Stat(
		partialUpdatePath(dir, manifest),
	)

	if err != nil {
		t.Fatal(err)
	}

	if info.Size() != int64(split) {
		t.Fatalf(
			"Partial size: %d, expected %d",
			info.Size(), split,
		)
	}

	path, err := downloadUpdateFrom(
		context.Background(),
		manifest, dir, server.URL, server.Client(),
	)

	if err != nil {
		t.Fatal(err)
	}

	result, err := os.ReadFile(path)

	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(result, data) {
		t.Fatal("Resumed download corrupted")
	}

	if requests.Load() != 2 {
		t.Fatal("Unexpected request count")
	}
}

func TestUpdateContentRange(t *testing.T) {
	cases := []struct {
		value string
		valid bool
	}{
		{"bytes 50-99/100", true},
		{"bytes 0-99/100", false},
		{"bytes 51-99/100", false},
		{"bytes 50-99/200", false},
		{"bytes 50-98/100", false},
		{"invalid", false},
		{"", false},
	}

	for _, tc := range cases {
		err := validateContentRange(
			tc.value, 50, 100,
		)

		if (err == nil) != tc.valid {
			t.Errorf(
				"Unexpected validation for %q",
				tc.value,
			)
		}
	}
}

func TestResumeCorruptedPartial(t *testing.T) {
	data := []byte("verified update")
	digest := sha256.Sum256(data)

	manifest := &UpdateManifest{
		Sequence: 10,
		Size:     int64(len(data)),
		SHA256:   fmt.Sprintf("%x", digest),
	}

	dir := t.TempDir()

	path := partialUpdatePath(dir, manifest)

	if err := os.WriteFile(
		path,
		bytes.Repeat([]byte{0}, len(data)),
		0600,
	); err != nil {
		t.Fatal(err)
	}

	_, err := downloadUpdateFrom(
		context.Background(),
		manifest,
		dir,
		"",
		http.DefaultClient,
	)

	if err == nil {
		t.Fatal("Corrupted update accepted")
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("Corrupted partial was not removed")
	}
}
