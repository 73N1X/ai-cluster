package main

import (
	"fmt"
	"strings"
)

func inferenceOffloadDiagnostics(
	output *inferenceOutputBuffer,
) string {

	raw, truncated := output.Snapshot()
	lower := strings.ToLower(raw)

	return fmt.Sprintf(
		"log_bytes=%d truncated=%t cuda=%t offloading=%t offloaded=%t model_buffer=%t cpu_buffer=%t cuda_error=%t",
		len(raw),
		truncated,
		strings.Contains(lower, "cuda"),
		strings.Contains(lower, "offloading"),
		strings.Contains(lower, "offloaded"),
		strings.Contains(lower, "model buffer size"),
		strings.Contains(lower, "cpu model buffer"),
		strings.Contains(lower, "cuda error"),
	)
}
