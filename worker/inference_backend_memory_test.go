package main

import "testing"

func TestVulkanBackendMemory(t *testing.T) {

	output := newInferenceOutputBuffer(64 * 1024)

	output.Write([]byte(`
load_tensors: offloaded 29/29 layers to GPU
load_tensors: Vulkan0 model buffer size = 4168.00 MiB
llama_kv_cache: Vulkan0 KV buffer size = 56.00 MiB
llama_context: Vulkan0 compute buffer size = 35.00 MiB
load_tensors: Vulkan_Host model buffer size = 128.00 MiB
`))

	if err := verifyBackendInferenceOffload(
		output,
		"Vulkan",
	); err != nil {

		t.Fatal(err)
	}

	model, err := measureBackendModelBuffer(
		output,
		"Vulkan",
	)

	if err != nil {
		t.Fatal(err)
	}

	if model != 4168*inferenceMiB {
		t.Fatal("Incorrect Vulkan model allocation")
	}

	kv, compute, err :=
		measureBackendAdditionalBuffers(
			output,
			"Vulkan",
		)

	if err != nil {
		t.Fatal(err)
	}

	if kv != 56*inferenceMiB ||
		compute != 35*inferenceMiB {

		t.Fatal("Incorrect Vulkan buffer measurements")
	}
}

func TestVulkanOffloadRejectsInvalidAllocations(t *testing.T) {

	cases := map[string]string{

		"CUDA allocation": `
offloaded 29/29 layers to GPU
CUDA0 model buffer size = 4096 MiB
`,

		"CPU allocation": `
offloaded 29/29 layers to GPU
CPU model buffer size = 4096 MiB
`,

		"Vulkan host allocation": `
offloaded 29/29 layers to GPU
Vulkan_Host model buffer size = 4096 MiB
`,

		"Wrong logical GPU": `
offloaded 29/29 layers to GPU
Vulkan1 model buffer size = 4096 MiB
`,

		"Partial offload": `
offloaded 15/29 layers to GPU
Vulkan0 model buffer size = 4096 MiB
`,

		"Zero allocation": `
offloaded 29/29 layers to GPU
Vulkan0 model buffer size = 0 MiB
`,

		"Excessive allocation": `
offloaded 29/29 layers to GPU
Vulkan0 model buffer size = 999999999 MiB
`,
	}

	for name, logs := range cases {

		t.Run(name, func(t *testing.T) {

			output := newInferenceOutputBuffer(
				64 * 1024,
			)

			output.Write([]byte(logs))

			if err := verifyBackendInferenceOffload(
				output,
				"Vulkan",
			); err == nil {

				t.Fatal("Invalid Vulkan offload accepted")
			}
		})
	}
}

func TestBackendMemoryIsolation(t *testing.T) {

	output := newInferenceOutputBuffer(64 * 1024)

	output.Write([]byte(`
offloaded 29/29 layers to GPU
CUDA0 model buffer size = 4096 MiB
Vulkan0 model buffer size = 2048 MiB
`))

	cuda, err := measureBackendModelBuffer(
		output,
		"CUDA",
	)

	if err != nil {
		t.Fatal(err)
	}

	vulkan, err := measureBackendModelBuffer(
		output,
		"Vulkan",
	)

	if err != nil {
		t.Fatal(err)
	}

	if cuda != 4096*inferenceMiB ||
		vulkan != 2048*inferenceMiB {

		t.Fatal("Backend memory measurements mixed")
	}
}
