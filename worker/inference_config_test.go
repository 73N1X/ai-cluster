package main

import (
	"ai-cluster/protocol"
	"strings"
	"testing"
)

func TestInferenceServerConfiguration(t *testing.T) {
	resources := &inferenceResources{
		ModelFile: "C:/AICluster/models/model.gguf",

		Model: &protocol.ModelDistribution{
			ID:            "test-coder",
			ContextTokens: 32768,
		},
	}

	config := inferenceServerConfig{
		Port:          18080,
		APIKey:        strings.Repeat("a", 64),
		ContextTokens: 2048,
		GPUDevice:     0,
	}

	args, err := buildInferenceServerArgs(
		resources, config,
	)

	if err != nil {
		t.Fatal(err)
	}

	options := make(map[string]string)

	for i := 0; i < len(args); {
		if args[i] == "--no-context-shift" ||
			args[i] == "--jinja" {
			options[args[i]] = "true"
			i++
			continue
		}

		if i+1 >= len(args) {
			t.Fatalf("Missing value for argument: %s", args[i])
		}

		options[args[i]] = args[i+1]
		i += 2
	}

	expected := map[string]string{
		"--jinja":            "true",
		"--no-context-shift": "true",
		"--host":             "127.0.0.1",
		"--port":             "18080",
		"--api-key":          config.APIKey,
		"--ctx-size":         "2048",
		"--parallel":         "1",
		"--device":           "CUDA0",
		"--n-gpu-layers":     "999",
		"--model":            resources.ModelFile,
	}

	for key, value := range expected {
		if options[key] != value {
			t.Fatal(
				"Unexpected inference argument:", key,
			)
		}
	}

	cases := map[string]func(*inferenceServerConfig){

		"invalid port": func(c *inferenceServerConfig) {
			c.Port = 0
		},

		"missing authentication": func(c *inferenceServerConfig) {
			c.APIKey = ""
		},

		"excessive context": func(c *inferenceServerConfig) {
			c.ContextTokens = 65536
		},

		"invalid CUDA device": func(c *inferenceServerConfig) {
			c.GPUDevice = -1
		},
	}

	for name, modify := range cases {
		t.Run(name, func(t *testing.T) {
			invalid := config

			modify(&invalid)

			if _, err := buildInferenceServerArgs(
				resources, invalid,
			); err == nil {
				t.Fatal("Invalid configuration accepted")
			}
		})
	}

	t.Log("Local-only inference configuration verified")
	t.Log("Inference authentication enforced")
	t.Log("CUDA device selection validated")
}
