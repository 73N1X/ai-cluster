package main

import (
	"ai-cluster/protocol"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestArtifactResumeAndCache(t *testing.T) {
	data := bytes.Repeat(
		[]byte("AI-Cluster-Runtime"),
		8192,
	)

	digest := sha256.Sum256(data)

	p := protocol.RuntimePackage{
		Filename: "runtime-test.zip",
		SHA256:   hex.EncodeToString(digest[:]),
		Size:     int64(len(data)),
	}

	var requests atomic.Int32

	offset := len(data) / 3

	server := httptest.NewServer(
		http.HandlerFunc(func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			requests.Add(1)

			expected := fmt.Sprintf(
				"bytes=%d-", offset,
			)

			if r.Header.Get("Range") != expected {
				http.Error(
					w, "Unexpected Range", 400,
				)

				return
			}

			w.Header().Set(
				"Content-Range",
				fmt.Sprintf(
					"bytes %d-%d/%d",
					offset,
					len(data)-1,
					len(data),
				),
			)

			w.Header().Set(
				"Content-Length",
				fmt.Sprint(len(data)-offset),
			)

			w.WriteHeader(http.StatusPartialContent)
			w.Write(data[offset:])
		}),
	)

	defer server.Close()

	dir := t.TempDir()

	partial := filepath.Join(
		dir, p.SHA256+".part",
	)

	if err := os.WriteFile(
		partial, data[:offset], 0600,
	); err != nil {
		t.Fatal(err)
	}

	path, err := downloadArtifactFrom(
		context.Background(),
		p,
		dir,
		server.URL,
		server.Client(),
	)

	if err != nil {
		t.Fatal(err)
	}

	actual, err := os.ReadFile(path)

	if err != nil ||
		!bytes.Equal(actual, data) {
		t.Fatal("Artifact content mismatch")
	}

	if _, err := os.Stat(partial); !os.IsNotExist(err) {
		t.Fatal("Partial artifact was not removed")
	}

	second, err := downloadArtifactFrom(
		context.Background(),
		p,
		dir,
		server.URL,
		server.Client(),
	)

	if err != nil || second != path {
		t.Fatal("Artifact cache reuse failed")
	}

	if requests.Load() != 1 {
		t.Fatal("Cached artifact downloaded again")
	}
}

func TestArtifactHashMismatch(t *testing.T) {
	expected := []byte("correct package")
	wrong := []byte("corrupt package")

	digest := sha256.Sum256(expected)

	p := protocol.RuntimePackage{
		Filename: "runtime-test.zip",
		SHA256:   hex.EncodeToString(digest[:]),
		Size:     int64(len(expected)),
	}

	server := httptest.NewServer(
		http.HandlerFunc(func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			w.Write(wrong)
		}),
	)

	defer server.Close()

	dir := t.TempDir()

	_, err := downloadArtifactFrom(
		context.Background(),
		p,
		dir,
		server.URL,
		server.Client(),
	)

	if err == nil {
		t.Fatal("Invalid artifact accepted")
	}

	if _, err := os.Stat(
		filepath.Join(dir, p.SHA256+".zip"),
	); !os.IsNotExist(err) {
		t.Fatal("Invalid artifact activated")
	}
}
