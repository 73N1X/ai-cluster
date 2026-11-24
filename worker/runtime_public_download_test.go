package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPublicRuntimeArtifacts(t *testing.T) {
	if os.Getenv("AI_CLUSTER_TEST_PUBLIC_ARTIFACTS") != "1" {
		t.Skip("Public artifact tests disabled")
	}

	root := "/opt/ai-cluster/releases"

	data, err := os.ReadFile(
		filepath.Join(
			root, "runtimes", "dev", "catalog.json",
		),
	)

	if err != nil {
		t.Fatal(err)
	}

	catalog, err := verifyRuntimeCatalog(data)

	if err != nil {
		t.Fatal(err)
	}

	client := &http.Client{
		Transport: newUpdateTransport(),
		Timeout:   30 * time.Second,
		CheckRedirect: func(
			*http.Request,
			[]*http.Request,
		) error {
			return http.ErrUseLastResponse
		},
	}

	defer client.CloseIdleConnections()

	for _, distribution := range catalog.Runtimes {

		for _, p := range distribution.Packages {

			t.Run(p.Filename, func(t *testing.T) {

				path := filepath.Join(
					root,
					"artifacts",
					"sha256",
					p.SHA256+".zip",
				)

				file, err := os.Open(path)

				if err != nil {
					t.Fatal(err)
				}

				defer file.Close()

				const length int64 = 65536

				offsets := []int64{
					0,
					p.Size / 2,
					p.Size - length,
				}

				for _, offset := range offsets {

					end := offset + length - 1

					url := runtimeArtifactBase +
						"/" + p.SHA256 + ".zip"

					req, err := http.NewRequestWithContext(
						context.Background(),
						http.MethodGet,
						url,
						nil,
					)

					if err != nil {
						t.Fatal(err)
					}

					req.Header.Set(
						"Range",
						fmt.Sprintf(
							"bytes=%d-%d",
							offset, end,
						),
					)

					req.Header.Set(
						"Accept-Encoding", "identity",
					)

					resp, err := client.Do(req)

					if err != nil {
						t.Fatal(err)
					}

					body, readErr := io.ReadAll(
						io.LimitReader(
							resp.Body, length+1,
						),
					)

					resp.Body.Close()

					if readErr != nil {
						t.Fatal(readErr)
					}

					if resp.StatusCode != 206 {
						t.Fatalf(
							"HTTP %d | CF-Ray=%s",
							resp.StatusCode,
							resp.Header.Get("CF-Ray"),
						)
					}

					expectedRange := fmt.Sprintf(
						"bytes %d-%d/%d",
						offset, end, p.Size,
					)

					if resp.Header.Get("Content-Range") !=
						expectedRange {
						t.Fatal("Content-Range mismatch")
					}

					expected := make([]byte, int(length))

					if _, err := file.ReadAt(
						expected, offset,
					); err != nil {
						t.Fatal(err)
					}

					if !bytes.Equal(body, expected) {
						t.Fatal("Artifact content mismatch")
					}

					t.Logf(
						"HTTP 206 | offset=%d | bytes=%d | cache=%s",
						offset,
						len(body),
						resp.Header.Get("CF-Cache-Status"),
					)
				}
			})
		}
	}

	t.Log("All public runtime artifacts verified")
}
