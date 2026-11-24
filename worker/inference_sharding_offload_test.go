package main

import "testing"

func TestShardedOffloadValidation(t *testing.T) {

	cases := []struct {
		name  string
		text  string
		valid bool
	}{
		{
			"normal input layer",
			`CPU_Mapped model buffer size = 128.00 MiB
CUDA0 model buffer size = 2048.00 MiB
CUDA1 model buffer size = 2048.00 MiB`,
			true,
		},
		{
			"zero CPU KV",
			`CPU KV buffer size = 0.00 MiB`,
			true,
		},
		{
			"CPU KV allocation",
			`CPU KV buffer size = 128.00 MiB`,
			false,
		},
		{
			"CPU compute allocation",
			`CPU compute buffer size = 32.00 MiB`,
			true,
		},
		{
			"mapped CPU compute allocation",
			`CPU_Mapped compute buffer size = 32.00 MiB`,
			true,
		},
		{
			"tensor fallback",
			`done_getting_tensors: tensor 'blk.0.weight' cannot be used with preferred buffer type CUDA0, using CPU instead`,
			false,
		},
		{
			"ambiguous tensor fallback",
			`done_getting_tensors: tensor 'weight' (and 10 others) cannot be used with preferred buffer type CUDA0, using CUDA_Host instead`,
			false,
		},
		{
			"empty output",
			"",
			false,
		},
	}

	for _, tc := range cases {

		t.Run(tc.name, func(t *testing.T) {

			err := validateShardedOffload(tc.text)

			if (err == nil) != tc.valid {

				t.Fatalf(
					"Expected valid=%t, got error=%v",
					tc.valid,
					err,
				)
			}
		})
	}
}
