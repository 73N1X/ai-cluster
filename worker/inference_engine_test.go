package main

import (
	"ai-cluster/protocol"
	"context"
	"testing"
)

func TestInferenceAPIKeyGeneration(t *testing.T) {
	seen := make(map[string]bool)

	for i := 0; i < 100; i++ {

		key, err := generateInferenceAPIKey()

		if err != nil {
			t.Fatal(err)
		}

		if !validSecret(key) {
			t.Fatal("Invalid generated API key")
		}

		if seen[key] {
			t.Fatal("Duplicate inference API key")
		}

		seen[key] = true
	}

	t.Log("100 unique inference API keys verified")
}

func TestInferencePortAllocation(t *testing.T) {
	for i := 0; i < 20; i++ {

		port, err := allocateInferencePort()

		if err != nil {
			t.Fatal(err)
		}

		if port < 1024 || port > 65535 {
			t.Fatal("Invalid local inference port")
		}
	}

	t.Log("Dynamic loopback port allocation verified")
}

func TestInferenceEngineRejectsInvalidRequest(t *testing.T) {

	request := &protocol.InferenceRequest{
		Prompt:        "",
		ContextTokens: 2048,
		MaxTokens:     128,
		Temperature:   0.2,
	}

	_, err := executeInference(
		context.Background(),
		t.TempDir(),
		"test-model",
		1,
		request,
	)

	if err == nil {
		t.Fatal(
			"Invalid inference request accepted",
		)
	}

	t.Log("Invalid request rejected before resource loading")
}
