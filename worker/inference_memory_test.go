package main

import "testing"

func TestMeasureCUDAModelBuffer(t *testing.T) {
	output := newInferenceOutputBuffer(4096)

	output.Write([]byte(
		"load_tensors: CUDA0 model buffer size = 4350.50 MiB\n",
	))

	measured, err := measureCUDAModelBuffer(output)

	if err != nil {
		t.Fatal(err)
	}

	expected := uint64(4350.50 * 1024 * 1024)

	if measured != expected {
		t.Fatalf(
			"Unexpected allocation: %d, expected %d",
			measured, expected,
		)
	}

	t.Log("CUDA model allocation:", measured, "bytes")
}

func TestRejectInvalidCUDAModelBuffer(t *testing.T) {
	cases := []string{
		"",
		"CPU model buffer size = 4350 MiB",
		"CUDA0 model buffer size = 0.00 MiB",
		"CUDA0 model buffer size = 999999999 MiB",
	}

	for _, input := range cases {
		output := newInferenceOutputBuffer(4096)
		output.Write([]byte(input))

		if _, err := measureCUDAModelBuffer(output); err == nil {
			t.Fatal("Invalid CUDA allocation accepted:", input)
		}
	}
}
