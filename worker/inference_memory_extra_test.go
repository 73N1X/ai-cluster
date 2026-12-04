package main

import "testing"

func TestAdditionalCUDABuffers(t *testing.T) {
	output := newInferenceOutputBuffer(8192)

	output.Write([]byte(
		"CUDA0 KV buffer size = 128.00 MiB\n" +
			"CUDA0 compute buffer size = 256.50 MiB\n" +
			"CUDA_Host compute buffer size = 512.00 MiB\n" +
			"CPU KV buffer size = 1024.00 MiB\n",
	))

	kv, compute, err :=
		measureAdditionalCUDABuffers(output)

	if err != nil {
		t.Fatal(err)
	}

	if kv != uint64(128*1024*1024) {
		t.Fatal("Incorrect CUDA KV measurement", kv)
	}

	if compute != uint64(256.50*1024*1024) {
		t.Fatal("Incorrect CUDA compute measurement", compute)
	}

	t.Log("CUDA KV buffer:", kv)
	t.Log("CUDA compute buffer:", compute)
	t.Log("Host and CPU buffers correctly excluded")
}

func TestMissingOptionalCUDABuffers(t *testing.T) {
	output := newInferenceOutputBuffer(4096)

	kv, compute, err :=
		measureAdditionalCUDABuffers(output)

	if err != nil || kv != 0 || compute != 0 {
		t.Fatal("Unexpected missing measurement handling")
	}
}

func TestInvalidAdditionalCUDABuffers(t *testing.T) {
	output := newInferenceOutputBuffer(4096)

	output.Write([]byte(
		"CUDA0 KV buffer size = 999999999 MiB\n",
	))

	if _, _, err :=
		measureAdditionalCUDABuffers(output); err == nil {

		t.Fatal("Invalid CUDA allocation accepted")
	}
}
