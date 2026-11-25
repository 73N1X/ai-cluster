package main

import (
	"ai-cluster/protocol"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func TestInferenceChatTemplate(t *testing.T) {

	const modelID = "qwen2.5-coder-7b-instruct-q4_k_m"

	template := inferenceChatTemplate(modelID)

	if template == "" {
		t.Fatal("missing embedded chat template")
	}

	hash := fmt.Sprintf(
		"%x",
		sha256.Sum256([]byte(template)),
	)

	const expectedHash = "cd8e9439f0570856fd70470bf8889ebd8b5d1107207f67a5efb46e342330527f"

	if hash != expectedHash {
		t.Fatal("unexpected template hash")
	}

	if !strings.Contains(template, "<tool_call>") ||
		!strings.Contains(template, "<tool_response>") {

		t.Fatal("tool calling template incomplete")
	}

	if inferenceChatTemplate("unknown-model") != "" {
		t.Fatal("unexpected template override")
	}

	resources := &inferenceResources{
		ModelFile: "C:/AICluster/models/model.gguf",

		Model: &protocol.ModelDistribution{
			ID:            modelID,
			ContextTokens: 32768,
		},
	}

	config := inferenceServerConfig{
		Port:          18080,
		APIKey:        strings.Repeat("a", 64),
		ContextTokens: 4096,
		GPUDevice:     0,
	}

	args, err := buildInferenceServerArgs(
		resources,
		config,
	)

	if err != nil {
		t.Fatal(err)
	}

	jinjaIndex := -1
	templateIndex := -1

	for i, arg := range args {

		switch arg {

		case "--jinja":
			jinjaIndex = i

		case "--chat-template":

			if templateIndex != -1 {
				t.Fatal("duplicate template argument")
			}

			templateIndex = i
		}
	}

	if jinjaIndex == -1 ||
		templateIndex <= jinjaIndex ||
		templateIndex+1 >= len(args) {

		t.Fatal("invalid Jinja argument ordering")
	}

	if args[templateIndex+1] != template {
		t.Fatal("embedded template not forwarded")
	}

	resources.Model.ID = "unknown-model"

	args, err = buildInferenceServerArgs(
		resources,
		config,
	)

	if err != nil {
		t.Fatal(err)
	}

	for _, arg := range args {

		if arg == "--chat-template" {
			t.Fatal("unexpected override for unknown model")
		}
	}

	t.Log("Official template hash verified")
	t.Log("Model-specific override verified")
	t.Log("Native Jinja argument ordering verified")
}
