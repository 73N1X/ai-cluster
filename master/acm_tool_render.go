package main

import (
	"strings"
	"unicode/utf8"
)

const (
	acmToolEvidenceHeadBytes = 768
	acmToolEvidenceTailBytes = 256

	acmToolCompactedMarker = "[Compacted historical tool result; " +
		"summary, not original output]\n"
)

// Return an exact UTF-8 prefix without splitting a rune.
func acmEvidencePrefix(
	value string,
	limit int,
) string {

	if limit <= 0 {
		return ""
	}

	if len(value) <= limit {
		return value
	}

	for limit > 0 &&
		!utf8.RuneStart(value[limit]) {

		limit--
	}

	return value[:limit]
}

// Return an exact UTF-8 suffix without splitting a rune.
func acmEvidenceSuffix(
	value string,
	limit int,
) string {

	if limit <= 0 {
		return ""
	}

	if len(value) <= limit {
		return value
	}

	start := len(value) - limit

	for start < len(value) &&
		!utf8.RuneStart(value[start]) {

		start++
	}

	return value[start:]
}

// Preserve bounded, verbatim excerpts of the original
// tool output. Never invent or reconstruct source data.
func acmToolLiteralEvidence(
	original string,
) string {

	if !utf8.ValidString(original) ||
		len(original) == 0 {

		return ""
	}

	if len(original) <=
		acmToolEvidenceHeadBytes+
			acmToolEvidenceTailBytes {

		return original
	}

	head := acmEvidencePrefix(
		original,
		acmToolEvidenceHeadBytes,
	)

	tail := acmEvidenceSuffix(
		original,
		acmToolEvidenceTailBytes,
	)

	return head +
		"\n[Middle portion omitted by ACM]\n" +
		tail
}

// Cache and validation retain canonical JSON.
// Only the consumer-facing representation changes.
func renderACMToolSummary(
	original string,
	encoded string,
) string {

	summary, err := decodeACMSummary(encoded)

	if err != nil {

		// Preserve the existing representation for
		// legacy callers using plain-text summaries.
		return acmToolCompactedMarker + encoded
	}

	var output strings.Builder

	output.WriteString(acmToolCompactedMarker)

	evidence := acmToolLiteralEvidence(original)

	if evidence != "" {

		output.WriteString(
			"\nOriginal tool output excerpts (verbatim):\n",
		)

		output.WriteString(
			"[BEGIN ORIGINAL TOOL DATA]\n",
		)

		output.WriteString(evidence)

		output.WriteString(
			"\n[END ORIGINAL TOOL DATA]\n",
		)
	}

	output.WriteString(
		"\nGenerated summary of historical tool output:\n",
	)

	output.WriteString(
		"The summary is derived information, " +
			"not original tool output.\n",
	)

	writeSection := func(
		heading string,
		values []string,
	) {

		hasContent := false

		for _, value := range values {

			if strings.TrimSpace(value) != "" {

				hasContent = true
				break
			}
		}

		if !hasContent {
			return
		}

		output.WriteString("\n")
		output.WriteString(heading)
		output.WriteString(":\n")

		for _, value := range values {

			if strings.TrimSpace(value) == "" {
				continue
			}

			output.WriteString("- ")
			output.WriteString(value)
			output.WriteString("\n")
		}
	}

	// Prioritize observations over descriptions
	// of the tool invocation itself.

	writeSection(
		"IMPORTANT FACTS",
		summary.ImportantFacts,
	)

	writeSection(
		"FILES AND IDENTIFIERS",
		summary.FilesAndIdentifiers,
	)

	writeSection(
		"KNOWN ERRORS",
		summary.KnownErrors,
	)

	writeSection(
		"TEST RESULTS",
		summary.TestResults,
	)

	writeSection(
		"TOOL FINDINGS",
		summary.ToolResults,
	)

	writeSection(
		"REQUIREMENTS",
		summary.Requirements,
	)

	writeSection(
		"CONSTRAINTS",
		summary.Constraints,
	)

	writeSection(
		"DECISIONS",
		summary.Decisions,
	)

	writeSection(
		"COMPLETED TASKS",
		summary.CompletedTasks,
	)

	writeSection(
		"PENDING TASKS",
		summary.PendingTasks,
	)

	writeSection(
		"HISTORICAL OBJECTIVE",
		[]string{summary.Objective},
	)

	writeSection(
		"HISTORICAL STATE",
		[]string{summary.CurrentState},
	)

	return output.String()
}
