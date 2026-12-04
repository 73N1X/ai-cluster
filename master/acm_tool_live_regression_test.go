package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestACMActualToolSummaryRegression(t *testing.T) {

	raw := "{\n  \"schema\": 1,\n  \"objective\": \"Inspect the source file /srv/orchid/worker.go for diagnostic information.\",\n  \"current_state\": \"The file /srv/orchid/worker.go has been inspected. The diagnostic record E_QUEUE_731 is associated with the file and function ProcessQueue. All historical diagnostic records (from 0000 to 0549) indicate that the service was inspected, configuration was reviewed, and no additional action was required. The record indicates a consistent, stable state with no detected issues.\",\n  \"requirements\": [],\n  \"decisions\": [],\n  \"important_facts\": [\n    \"File path: /srv/orchid/worker.go\",\n    \"Function under inspection: ProcessQueue\",\n    \"Diagnostic code: E_QUEUE_731\",\n    \"Record ID: 8d54bd8ed573\",\n    \"All historical diagnostic records (0000–0549) confirm no additional action is required\"\n  ],\n  \"completed_tasks\": [\n    \"Inspection of source file /srv/orchid/worker.go completed\",\n    \"Review of historical diagnostic records completed\"\n  ],\n  \"pending_tasks\": [],\n  \"files_and_identifiers\": [\n    \"/srv/orchid/worker.go\",\n    \"Record ID: 8d54bd8ed573\",\n    \"Diagnostic code: E_QUEUE_731\"\n  ],\n  \"tool_results\": [\n    {\n      \"tool_call_id\": \"call_acm_historical\",\n      \"result\": \"FILE: /srv/orchid/worker.go\\nFUNCTION: ProcessQueue\\nDIAGNOSTIC: E_QUEUE_731\\nRecord ID: 8d54bd8ed573\\nHistorical diagnostic record 0000: service inspected, configuration reviewed, no additional action required.\\n... (continues through record 0549)\"\n    }\n  ],\n  \"known_errors\": [],\n  \"test_results\": [],\n  \"constraints\": []\n}"

	summary, err := decodeACMSummary(raw)

	if err != nil {
		t.Fatal(err)
	}

	if len(summary.ToolResults) != 1 {
		t.Fatal("unexpected tool result count")
	}

	for _, expected := range []string{
		"call_acm_historical",
		"ProcessQueue",
		"E_QUEUE_731",
		"/srv/orchid/worker.go",
	} {

		if !strings.Contains(
			summary.ToolResults[0],
			expected,
		) {
			t.Fatalf("missing historical fact: %s", expected)
		}
	}

	encoded, err := json.Marshal(summary)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := decodeACMSummary(
		string(encoded),
	); err != nil {
		t.Fatal(err)
	}

	t.Log("Actual GPU output accepted")
	t.Log("Tool identity and historical facts preserved")
	t.Log("Canonical roundtrip successful")
}

func TestACMToolSummaryRejectInvalidTypes(t *testing.T) {

	cases := []string{
		`[123]`,
		`[null]`,
		`[["nested"]]`,
		`[{"tool_call_id":"call_1","result":123}]`,
		`[{"tool_call_id":"call_1","result":null}]`,
		`[{"tool_call_id":"call_1"}]`,
		`[{"tool_call_id":"","result":"output"}]`,
		`[{"tool_call_id":"invalid id","result":"output"}]`,
		`[{"tool_call_id":"call_1","result":"output","extra":true}]`,
	}

	for _, field := range cases {

		raw := `{"schema":1,"objective":"Test","current_state":"Known","tool_results":` +
			field + "}"

		if _, err := decodeACMSummary(raw); err == nil {
			t.Fatalf("invalid representation accepted: %s", field)
		}
	}
}

func TestACMToolSummaryMixedRepresentations(t *testing.T) {

	raw := `{
        "schema":1,
        "objective":"Test",
        "current_state":"Known",
        "tool_results":[
            "Original text",
            {
                "tool_call_id":"call_1",
                "result":"Observed output"
            }
        ]
    }`

	summary, err := decodeACMSummary(raw)

	if err != nil {
		t.Fatal(err)
	}

	if len(summary.ToolResults) != 2 ||
		summary.ToolResults[0] != "Original text" ||
		!strings.Contains(
			summary.ToolResults[1], "call_1",
		) {
		t.Fatal("mixed representation not preserved")
	}
}
