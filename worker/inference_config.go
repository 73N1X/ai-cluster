package main

import (
	"ai-cluster/protocol"
	"fmt"
	"strconv"
)

type inferenceServerConfig struct {
	Port   int
	APIKey string

	ContextTokens int
	GPUDevice     int
}

func buildInferenceServerArgs(
	resources *inferenceResources,
	config inferenceServerConfig,
) ([]string, error) {

	if resources == nil ||
		resources.Model == nil ||
		resources.ModelFile == "" {
		return nil, fmt.Errorf(
			"missing inference resources",
		)
	}

	if config.Port < 1024 ||
		config.Port > 65535 {
		return nil, fmt.Errorf(
			"invalid inference port",
		)
	}

	if !validSecret(config.APIKey) {
		return nil, fmt.Errorf(
			"invalid inference API key",
		)
	}

	if config.ContextTokens <
		protocol.MinInferenceContext ||
		config.ContextTokens >
			protocol.MaxInferenceContext ||
		config.ContextTokens >
			resources.Model.ContextTokens {
		return nil, fmt.Errorf(
			"unsupported context size",
		)
	}

	if config.GPUDevice < 0 ||
		config.GPUDevice >= 32 {
		return nil, fmt.Errorf(
			"invalid inference device",
		)
	}

	backend := "CUDA"

	if resources.Runtime != nil {

		switch resources.Runtime.Backend {

		case "CUDA", "":
			backend = "CUDA"

		case "Vulkan":
			backend = "Vulkan"

		default:
			return nil, fmt.Errorf(
				"unsupported inference backend",
			)
		}
	}

	args := []string{
		"--model", resources.ModelFile,

		"--alias", resources.Model.ID,

		"--host", "127.0.0.1",
		"--port", strconv.Itoa(config.Port),

		"--api-key", config.APIKey,

		"--ctx-size",
		strconv.Itoa(config.ContextTokens),

		"--parallel", "1",

		"--device",
		fmt.Sprintf("%s%d", backend, config.GPUDevice),

		"--n-gpu-layers", "999",
		"--fit", "off",
		"--cache-type-k", "f16",
		"--cache-type-v", "f16",
		"--verbosity", "4",
		"--log-colors", "off",
		"--no-context-shift",
		"--jinja",

		"--batch-size", "256",
		"--ubatch-size", "128",
	}

	if template := inferenceChatTemplate(
		resources.Model.ID,
	); template != "" {

		args = append(args,
			"--chat-template", template,
		)
	}

	return args, nil
}
