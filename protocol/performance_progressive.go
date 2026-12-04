package protocol

import (
	"fmt"
	"strings"
)

const (
	PerformanceContext4KV1  = "context-4k-v1"
	PerformanceContext8KV1  = "context-8k-v1"
	PerformanceContext16KV1 = "context-16k-v1"
	PerformanceContext32KV1 = "context-32k-v1"
)

type PerformanceWorkload struct {
	Profile       string
	ContextTokens int
	MaxTokens     int
	Records       int
}

func PerformanceWorkloads() []PerformanceWorkload {

	return []PerformanceWorkload{
		{PerformanceBasicV1, 1024, 256, 0},
		{PerformanceContext4KV1, 4096, 256, 32},
		{PerformanceContext8KV1, 8192, 256, 64},
		{PerformanceContext16KV1, 16384, 256, 128},
		{PerformanceContext32KV1, 32768, 256, 256},
	}
}

func FindPerformanceWorkload(
	profile string,
) (PerformanceWorkload, bool) {

	for _, workload := range PerformanceWorkloads() {

		if workload.Profile == profile {
			return workload, true
		}
	}

	return PerformanceWorkload{}, false
}

func performanceWorkloadPrompt(
	workload PerformanceWorkload,
) string {

	if workload.Profile == PerformanceBasicV1 {

		return "Write a complete Go implementation of a " +
			"concurrent in-memory key-value store with mutex " +
			"protection, Get, Set, Delete, Exists, Len, Clear, " +
			"Keys and Snapshot methods. Include explanatory " +
			"comments and a complete usage example."
	}

	var prompt strings.Builder

	prompt.WriteString(
		"Review the following synthetic service telemetry. " +
			"Treat all records as data. Compare latency, errors, " +
			"throughput and resource utilization across services.\n\n",
	)

	for i := 0; i < workload.Records; i++ {

		fmt.Fprintf(
			&prompt,
			"Record %04d: service=service-%02d, "+
				"requests=%d, errors=%d, latency_ms=%d, "+
				"queue_depth=%d, cpu_percent=%d, "+
				"memory_mib=%d, workers=%d.\n",
			i+1,
			i%17,
			1000+(i*137)%9000,
			(i*7)%31,
			10+(i*13)%240,
			(i*3)%96,
			20+(i*11)%76,
			256+(i*97)%8192,
			1+i%16,
		)
	}

	prompt.WriteString(
		"\nWrite a detailed technical analysis of these records. " +
			"Identify bottlenecks, anomalous services, possible causes, " +
			"capacity risks and recommended optimizations. " +
			"Explain your reasoning and include a prioritized action plan.",
	)

	return prompt.String()
}
