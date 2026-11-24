package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestModelDownloadRealRange(t *testing.T) {
	path := os.Getenv("AI_CLUSTER_TEST_MODEL_CATALOG")

	if path == "" ||
		os.Getenv("AI_CLUSTER_TEST_MODEL_NETWORK") != "1" {
		t.Skip("Real model network test not enabled")
	}

	data, err := os.ReadFile(path)

	if err != nil {
		t.Fatal(err)
	}

	catalog, err := verifyModelCatalog(data)

	if err != nil {
		t.Fatal(err)
	}

	model, err := findModelDistribution(
		catalog,
		"qwen2.5-coder-7b-instruct-q4_k_m",
	)

	if err != nil {
		t.Fatal(err)
	}

	artifact := model.Files[0]

	address, err := modelArtifactURL(
		*model, artifact,
	)

	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		60*time.Second,
	)

	defer cancel()

	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		address,
		nil,
	)

	if err != nil {
		t.Fatal(err)
	}

	request.Header.Set("Range", "bytes=0-3")
	request.Header.Set("Accept-Encoding", "identity")

	response, err := modelArtifactClient.Do(request)

	if err != nil {
		t.Fatal("Real model request failed")
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusPartialContent {
		t.Fatal("Expected HTTP 206:", response.StatusCode)
	}

	expected := fmt.Sprintf(
		"bytes 0-3/%d",
		artifact.Size,
	)

	if response.Header.Get("Content-Range") != expected {
		t.Fatal("Unexpected Content-Range")
	}

	content, err := io.ReadAll(
		io.LimitReader(response.Body, 5),
	)

	if err != nil || string(content) != "GGUF" {
		t.Fatal("Invalid GGUF magic")
	}

	t.Log("Real CDN:", response.Request.URL.Hostname())
	t.Log("HTTP status:", response.StatusCode)
	t.Log("Content-Range:", expected)
	t.Log("GGUF magic:", string(content))
	t.Log("Real Go model download client validated")
}
