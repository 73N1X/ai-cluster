package main

import (
	"strings"
	"testing"
)

const syntheticShardLayers = `
load_tensors: layer 0 assigned to device CUDA0, is_swa = 0
load_tensors: layer 1 assigned to device CUDA0, is_swa = 0
load_tensors: layer 2 assigned to device CUDA1, is_swa = 0
load_tensors: offloaded 3/3 layers to GPU
`

const syntheticShardBuffers = `
load_tensors: CUDA0 model buffer size = 2048.00 MiB
load_tensors: CUDA1 model buffer size = 1024.00 MiB
llama_kv_cache: CUDA0 KV buffer size = 64.00 MiB
llama_kv_cache: CUDA1 KV buffer size = 32.00 MiB
llama_context: CUDA0 compute buffer size = 128.00 MiB
llama_context: CUDA1 compute buffer size = 64.00 MiB
`

func TestCUDAInferenceShardLayerInventory(t *testing.T) {

	layers, err := parseCUDAInferenceShardLayers(
		syntheticShardLayers, 2,
	)

	if err != nil {
		t.Fatal(err)
	}

	if layers[0] != 2 || layers[1] != 1 {
		t.Fatal("Incorrect layer distribution")
	}
}

func TestCUDAInferenceShardRejectInvalidLayers(t *testing.T) {

	cases := []string{

		strings.Replace(
			syntheticShardLayers,
			"CUDA1", "CPU", 1,
		),

		strings.Replace(
			syntheticShardLayers,
			"CUDA1", "CUDA2", 1,
		),

		strings.Replace(
			syntheticShardLayers,
			"CUDA1", "CUDA0", 1,
		),

		strings.Replace(
			syntheticShardLayers,
			"3/3", "2/3", 1,
		),

		strings.Replace(
			syntheticShardLayers,
			"layer 2", "layer 1", 1,
		),

		syntheticShardLayers + syntheticShardLayers,
	}

	for i, text := range cases {

		if _, err := parseCUDAInferenceShardLayers(
			text, 2,
		); err == nil {

			t.Fatalf("Invalid inventory accepted: %d", i)
		}
	}
}

func TestCUDAInferenceShardBufferInventory(t *testing.T) {

	buffers, err := parseCUDAInferenceShardBuffers(
		syntheticShardBuffers, 2,
	)

	if err != nil {
		t.Fatal(err)
	}

	if buffers[0].ModelBytes != 2048*inferenceMiB ||
		buffers[1].ModelBytes != 1024*inferenceMiB ||
		buffers[0].KVBytes != 64*inferenceMiB ||
		buffers[1].ComputeBytes != 64*inferenceMiB {

		t.Fatal("Incorrect device memory accounting")
	}
}

func TestCUDAInferenceShardRejectInvalidBuffers(t *testing.T) {

	cases := []string{

		strings.Replace(
			syntheticShardBuffers,
			"CUDA1 model",
			"CUDA2 model", 1,
		),

		strings.Replace(
			syntheticShardBuffers,
			"1024.00 MiB",
			"0.00 MiB", 1,
		),

		strings.Replace(
			syntheticShardBuffers,
			"CUDA1 KV",
			"CPU KV", 1,
		),

		syntheticShardBuffers + syntheticShardBuffers,
	}

	for i, text := range cases {

		if _, err := parseCUDAInferenceShardBuffers(
			text, 2,
		); err == nil {

			t.Fatalf("Invalid buffer inventory accepted: %d", i)
		}
	}
}
