package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLargeArtifactResume(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Sparse file test requires Linux")
	}

	const total int64 = 4683073536

	offsets := []int64{
		(1 << 31) + 4096,
		(1 << 32) + 4096,
		total - 4096,
	}

	for _, offset := range offsets {
		t.Run(
			fmt.Sprintf("offset_%d", offset),
			func(t *testing.T) {

				// Test Range validation at every offset.
				expectedRange := fmt.Sprintf(
					"bytes %d-%d/%d",
					offset,
					total-1,
					total,
				)

				if err := validateContentRange(
					expectedRange,
					offset,
					total,
				); err != nil {
					t.Fatal(err)
				}

				// Exercise the real append routine with
				// a small remaining transfer.
				simulatedTotal := offset + 4096

				payload := bytes.Repeat(
					[]byte{0xAB},
					4096,
				)

				path := filepath.Join(
					t.TempDir(),
					"model.part",
				)

				file, err := os.OpenFile(
					path,
					os.O_CREATE|os.O_RDWR,
					0600,
				)

				if err != nil {
					t.Fatal(err)
				}

				defer file.Close()

				if err := file.Truncate(offset); err != nil {
					t.Fatal(err)
				}

				server := httptest.NewServer(
					http.HandlerFunc(
						func(w http.ResponseWriter, r *http.Request) {

							expected := fmt.Sprintf(
								"bytes=%d-", offset,
							)

							if r.Header.Get("Range") != expected {
								t.Errorf(
									"Invalid Range: %s",
									r.Header.Get("Range"),
								)

								w.WriteHeader(400)
								return
							}

							w.Header().Set(
								"Content-Range",
								fmt.Sprintf(
									"bytes %d-%d/%d",
									offset,
									simulatedTotal-1,
									simulatedTotal,
								),
							)

							w.Header().Set(
								"Content-Length",
								"4096",
							)

							w.WriteHeader(
								http.StatusPartialContent,
							)

							w.Write(payload)
						},
					),
				)

				defer server.Close()

				manifest := &UpdateManifest{
					Size:     simulatedTotal,
					Filename: "model.gguf",
				}

				if err := appendUpdateData(
					context.Background(),
					file,
					manifest,
					server.URL,
					server.Client(),
					offset,
				); err != nil {
					t.Fatal(err)
				}

				info, err := file.Stat()

				if err != nil {
					t.Fatal(err)
				}

				if info.Size() != simulatedTotal {
					t.Fatal(
						"Incorrect final artifact size",
						info.Size(),
					)
				}

				actual := make([]byte, 4096)

				if _, err := file.ReadAt(
					actual,
					offset,
				); err != nil {
					t.Fatal(err)
				}

				if !bytes.Equal(actual, payload) {
					t.Fatal(
						"Resumed payload corrupted",
					)
				}

				t.Logf(
					"Resume verified: offset=%d | final_size=%d",
					offset,
					simulatedTotal,
				)
			},
		)
	}
}
