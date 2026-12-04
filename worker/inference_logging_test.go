package main

import (
	"ai-cluster/protocol"
	"strings"
	"testing"
)

func TestInferenceRequiredLogging(t *testing.T) {
	resources := &inferenceResources{
		Model: &protocol.ModelDistribution{
			ID:            "test-model",
			ContextTokens: 8192,
		},
		ModelFile: "test.gguf",
	}

	args, err := buildInferenceServerArgs(
		resources,
		inferenceServerConfig{
			Port:          18080,
			APIKey:        strings.Repeat("a", 64),
			ContextTokens: 1024,
			GPUDevice:     0,
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	required := map[string]string{
		"--verbosity":    "4",
		"--log-colors":   "off",
		"--fit":          "off",
		"--n-gpu-layers": "999",
	}

	for flag, value := range required {
		found := false

		for i := 0; i+1 < len(args); i++ {
			if args[i] == flag && args[i+1] == value {
				found = true
				break
			}
		}

		if !found {
			t.Fatalf(
				"Required argument missing: %s %s",
				flag, value,
			)
		}
	}

	found := false

	for _, arg := range args {
		if arg == "--no-context-shift" {
			found = true
		}
	}

	if !found {
		t.Fatal("Context shifting must be disabled")
	}

	t.Log("Required CUDA TRACE logging verified")
}
