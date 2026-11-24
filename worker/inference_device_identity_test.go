package main

import "testing"

func TestVulkanProcessIdentity(t *testing.T) {

	const expected = "0000:01:00.0"

	cases := []struct {
		name     string
		logs     string
		pci      string
		accepted bool
	}{

		{
			"Correct device",
			"llama_model_load: using device Vulkan0 (AMD Radeon GPU) (0000:01:00.0) - 7000 MiB free",
			expected,
			true,
		},

		{
			"Different device",
			"llama_model_load: using device Vulkan0 (AMD Radeon GPU) (0000:02:00.0) - 7000 MiB free",
			expected,
			false,
		},

		{
			"Unknown identity",
			"llama_model_load: using device Vulkan0 (AMD Radeon GPU) (unknown id) - 7000 MiB free",
			expected,
			false,
		},

		{
			"CUDA device",
			"llama_model_load: using device CUDA0 (NVIDIA GPU) (0000:01:00.0) - 7000 MiB free",
			expected,
			false,
		},

		{
			"Incorrect logical device",
			"llama_model_load: using device Vulkan1 (AMD Radeon GPU) (0000:01:00.0) - 7000 MiB free",
			expected,
			false,
		},

		{
			"Missing expected identity",
			"llama_model_load: using device Vulkan0 (AMD Radeon GPU) (0000:01:00.0) - 7000 MiB free",
			"",
			false,
		},

		{
			"Missing process identity",
			"offloaded 29/29 layers to GPU",
			expected,
			false,
		},

		{
			"Conflicting identities",
			`using device Vulkan0 (GPU) (0000:01:00.0) - 7000 MiB free
using device Vulkan0 (GPU) (0000:02:00.0) - 7000 MiB free`,
			expected,
			false,
		},
	}

	for _, tc := range cases {

		t.Run(tc.name, func(t *testing.T) {

			output := newInferenceOutputBuffer(
				64 * 1024,
			)

			output.Write([]byte(tc.logs))

			err := verifyVulkanProcessIdentity(
				output,
				tc.pci,
			)

			if (err == nil) != tc.accepted {

				t.Fatalf(
					"Identity accepted=%t expected=%t error=%v",
					err == nil,
					tc.accepted,
					err,
				)
			}
		})
	}
}
