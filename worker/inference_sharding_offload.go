package main

import (
	"fmt"
	"regexp"
	"strings"
)

var shardTensorFallbackPattern = regexp.MustCompile(
	`(?i)cannot be used with preferred buffer type`,
)

var shardCPUBufferPattern = regexp.MustCompile(
	`(?im)^\s*.*\bCPU(?:_Mapped)?\s+KV\s+buffer size\s*=\s*([0-9]+(?:\.[0-9]+)?)\s*MiB`,
)

func validateShardedOffload(text string) error {

	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("missing shard offload logs")
	}

	if shardTensorFallbackPattern.MatchString(text) {
		return fmt.Errorf(
			"sharded inference reported tensor buffer fallback",
		)
	}

	for _, match := range shardCPUBufferPattern.FindAllStringSubmatch(
		text, -1,
	) {

		if strings.Trim(match[1], "0.") != "" {

			return fmt.Errorf(
				"unexpected CPU KV buffer in sharded inference",
			)
		}
	}

	return nil
}
