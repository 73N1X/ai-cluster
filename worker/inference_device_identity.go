package main

import (
	"ai-cluster/protocol"
	"fmt"
	"regexp"
	"strings"
)

var inferencePCIPattern = regexp.MustCompile(
	`(?i)^[0-9a-f]{4}:[0-9a-f]{2}:[01][0-9a-f]\.[0-7]$`,
)

var inferenceVulkanIdentityPattern = regexp.MustCompile(
	`(?i)^(?:[a-z0-9_]+:[ \t]*)?using device[ \t]+Vulkan0[ \t]+\([^\r\n]*\)[ \t]+\(([0-9a-f]{4}:[0-9a-f]{2}:[01][0-9a-f]\.[0-7]|luid/[0-9a-f]{16}/[1-9][0-9]{0,9})\)[ \t]*-[ \t]*[0-9]+[ \t]+MiB free$`,
)

var inferenceDeviceDeclarationPattern = regexp.MustCompile(
	`(?i)(?:^|:[ \t]*)using device[ \t]+`,
)

func inferenceIdentityDiagnostic(line string) string {

	const limit = 256

	runes := []rune(line)

	if len(runes) > limit {
		runes = runes[:limit]
	}

	return fmt.Sprintf("%q", string(runes))
}

func verifyVulkanProcessIdentity(
	output *inferenceOutputBuffer,
	expectedIdentity string,
) error {

	if output == nil {
		return fmt.Errorf("missing Vulkan process output")
	}

	if !protocol.ValidVulkanExecutionIdentity(expectedIdentity) {
		return fmt.Errorf(
			"Vulkan physical identity unavailable",
		)
	}

	text, truncated := output.Snapshot()

	if truncated {
		return fmt.Errorf(
			"Vulkan device identity output truncated",
		)
	}

	return verifyVulkanIdentityLines(text, expectedIdentity)
}

func verifyVulkanIdentityLines(
	text string,
	expectedIdentity string,
) error {

	if !protocol.ValidVulkanExecutionIdentity(expectedIdentity) {
		return fmt.Errorf("invalid expected Vulkan identity")
	}

	confirmed := 0

	for _, raw := range strings.Split(text, "\n") {

		line := strings.TrimSpace(raw)

		if !inferenceDeviceDeclarationPattern.MatchString(line) {
			continue
		}

		declaration := inferenceDeviceDeclarationPattern.
			FindStringIndex(line)

		candidate := strings.TrimSpace(
			line[declaration[0]:],
		)

		candidate = strings.TrimLeft(candidate, ":")
		candidate = strings.TrimSpace(candidate)

		match := inferenceVulkanIdentityPattern.
			FindStringSubmatch(candidate)

		if len(match) != 2 {
			return fmt.Errorf(
				"unexpected inference device identity: %s",
				inferenceIdentityDiagnostic(line),
			)
		}

		if !strings.EqualFold(match[1], expectedIdentity) {

			return fmt.Errorf(
				"Vulkan physical device mismatch: expected=%s actual=%s",
				expectedIdentity,
				match[1],
			)
		}

		confirmed++
	}

	if confirmed == 0 {
		return fmt.Errorf(
			"Vulkan process physical identity not confirmed",
		)
	}

	return nil
}
