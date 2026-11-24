package main

import "testing"

func TestInferenceOffloadVerification(t *testing.T) {

	cases := []struct {
		name     string
		output   string
		expected bool
	}{
		{
			name: "Full CUDA offloading",

			output: `
load_tensors: offloaded 29/29 layers to GPU
load_tensors: CUDA0 model buffer size = 4350.50 MiB
`,

			expected: true,
		},
		{
			name: "Partial GPU offloading",

			output: `
load_tensors: offloaded 12/29 layers to GPU
load_tensors: CUDA0 model buffer size = 2100.00 MiB
`,

			expected: false,
		},
		{
			name: "CPU execution",

			output: `
load_tensors: CPU model buffer size = 4350.50 MiB
`,

			expected: false,
		},
		{
			name: "CUDA allocation missing",

			output: `
load_tensors: offloaded 29/29 layers to GPU
`,

			expected: false,
		},
		{
			name: "Invalid CUDA allocation",

			output: `
load_tensors: offloaded 29/29 layers to GPU
load_tensors: CUDA0 model buffer size = 0.00 MiB
`,

			expected: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buffer := newInferenceOutputBuffer(
				inferenceOutputLimit,
			)

			buffer.Write([]byte(tc.output))

			err := verifyInferenceOffload(buffer)

			if (err == nil) != tc.expected {
				t.Fatal(
					"Unexpected offload validation:",
					err,
				)
			}
		})
	}
}
