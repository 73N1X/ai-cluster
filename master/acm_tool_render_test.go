package main

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestACMToolEvidenceBoundaries(t *testing.T) {

	original := strings.Repeat("á漢🙂", 1000)

	for limit := 1; limit < 64; limit++ {

		head := acmEvidencePrefix(
			original, limit,
		)

		tail := acmEvidenceSuffix(
			original, limit,
		)

		if !utf8.ValidString(head) ||
			!utf8.ValidString(tail) {

			t.Fatal("invalid UTF-8 boundary")
		}

		if len(head) > limit ||
			len(tail) > limit {

			t.Fatal("evidence budget exceeded")
		}

		if !strings.HasPrefix(original, head) ||
			!strings.HasSuffix(original, tail) {

			t.Fatal("literal evidence modified")
		}
	}
}

func TestACMToolEvidenceBounded(t *testing.T) {

	head := "ORIGINAL HEADER\n"
	tail := "\nORIGINAL TRAILER"

	original := head +
		strings.Repeat("x", 60000) +
		tail

	evidence := acmToolLiteralEvidence(original)

	if !strings.HasPrefix(evidence, head) ||
		!strings.HasSuffix(evidence, tail) {

		t.Fatal("original boundary evidence lost")
	}

	if len(evidence) > 1100 {

		t.Fatal("evidence exceeds bounded size")
	}

	if !strings.Contains(
		evidence,
		"[Middle portion omitted by ACM]",
	) {

		t.Fatal("missing omission indicator")
	}
}

func TestACMToolHybridRendering(t *testing.T) {

	original :=
		"SOURCE: /example/module.go\n" +
			"SYMBOL: ProcessBatch\n" +
			"STATUS: E_BATCH_92\n" +
			strings.Repeat("diagnostic output\n", 5000) +
			"EXIT STATUS: 0\n"

	encoded := `{
        "schema":1,
        "objective":"Inspect module",
        "current_state":"Inspection completed",
        "important_facts":["Source inspected"],
        "files_and_identifiers":["/example/module.go"],
        "tool_results":["Diagnostic output reviewed"],
        "pending_tasks":["Verify deployment"]
    }`

	rendered := renderACMToolSummary(
		original,
		encoded,
	)

	for _, expected := range []string{
		acmToolCompactedMarker,
		"SYMBOL: ProcessBatch",
		"STATUS: E_BATCH_92",
		"EXIT STATUS: 0",
		"IMPORTANT FACTS:",
		"Source inspected",
		"PENDING TASKS:",
		"Verify deployment",
		"HISTORICAL OBJECTIVE:",
		"Inspect module",
		"HISTORICAL STATE:",
		"Inspection completed",
	} {

		if !strings.Contains(
			rendered, expected,
		) {

			t.Fatalf(
				"missing information: %s",
				expected,
			)
		}
	}

	if len(rendered) >= len(original) {

		t.Fatal("rendering does not compact output")
	}

	if strings.Contains(rendered, `"schema":1`) {

		t.Fatal("internal schema leaked into rendering")
	}

	if !utf8.ValidString(rendered) {

		t.Fatal("rendered content is invalid UTF-8")
	}
}

func TestACMToolRendererLegacyCompatibility(t *testing.T) {

	encoded := "Legacy plain-text summary"

	rendered := renderACMToolSummary(
		"original output",
		encoded,
	)

	if rendered != acmToolCompactedMarker+encoded {

		t.Fatal("legacy representation changed")
	}
}
