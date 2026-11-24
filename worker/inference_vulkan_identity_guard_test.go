package main

import "testing"

func TestVulkanIdentityGuard(t *testing.T) {

	valid := "llama_model_load_from_file_impl: using device Vulkan0 (RTX 4070) (0000:01:00.0) - 7180 MiB free"

	cases := []struct {
		name   string
		output string
		valid  bool
	}{
		{
			"correct physical device",
			valid,
			true,
		},
		{
			"windows line endings",
			valid + "\r\n",
			true,
		},
		{
			"wrong physical device",
			"using device Vulkan0 (Other GPU) (0000:02:00.0) - 8000 MiB free",
			false,
		},
		{
			"wrong logical device",
			"using device Vulkan1 (RTX 4070) (0000:01:00.0) - 7180 MiB free",
			false,
		},
		{
			"unknown PCI",
			"using device Vulkan0 (RTX 4070) (unknown) - 7180 MiB free",
			false,
		},
		{
			"missing identity",
			"server ready",
			false,
		},
		{
			"valid and conflicting device",
			valid + "\nusing device Vulkan0 (Other) (0000:02:00.0) - 8000 MiB free",
			false,
		},
		{
			"valid and unknown device",
			valid + "\nusing device Vulkan1 (Other) (unknown) - 8000 MiB free",
			false,
		},
		{
			"unexpected CUDA device",
			valid + "\nusing device CUDA0 (Other) (0000:02:00.0) - 8000 MiB free",
			false,
		},
	}

	for _, tc := range cases {

		t.Run(tc.name, func(t *testing.T) {

			err := verifyVulkanIdentityLines(
				tc.output,
				"0000:01:00.0",
			)

			if (err == nil) != tc.valid {
				t.Fatalf(
					"unexpected validation result: %v",
					err,
				)
			}
		})
	}
}

func TestVulkanIdentityRejectsTruncatedOutput(t *testing.T) {

	line := "using device Vulkan0 (RTX 4070) (0000:01:00.0) - 7180 MiB free"

	output := newInferenceOutputBuffer(len(line) + 1)

	_, _ = output.Write([]byte(
		"Earlier device information discarded\n",
	))

	_, _ = output.Write([]byte(line + "\n"))

	_, truncated := output.Snapshot()

	if !truncated {
		t.Fatal("Expected truncated output fixture")
	}

	if err := verifyVulkanProcessIdentity(
		output,
		"0000:01:00.0",
	); err == nil {
		t.Fatal("Truncated identity output accepted")
	}
}

func TestVulkanIdentityInformationalLogs(t *testing.T) {

	valid := "llama_model_load: using device Vulkan0 (RTX 4070) (0000:01:00.0) - 7180 MiB free"

	cases := []struct {
		name   string
		output string
		valid  bool
	}{
		{
			"Deduplication message",
			"llama_model_load: skipping device Vulkan1 (GPU) with id 0000:01:00.0 - already using device Vulkan0 (GPU) with the same id\n" + valid,
			true,
		},
		{
			"Additional logging prefix",
			"0.00.001 I " + valid,
			true,
		},
		{
			"Deduplication without actual declaration",
			"llama_model_load: skipping device Vulkan1 (GPU) - already using device Vulkan0 (GPU)",
			false,
		},
		{
			"Prefixed conflicting declaration",
			valid + "\n0.00.001 I llama_model_load: using device Vulkan0 (Other GPU) (0000:02:00.0) - 7180 MiB free",
			false,
		},
	}

	for _, tc := range cases {

		t.Run(tc.name, func(t *testing.T) {

			err := verifyVulkanIdentityLines(
				tc.output,
				"0000:01:00.0",
			)

			if (err == nil) != tc.valid {
				t.Fatalf("Unexpected identity result: %v", err)
			}
		})
	}
}
