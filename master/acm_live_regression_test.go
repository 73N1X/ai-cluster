package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestACMLiveSummaryRegression(t *testing.T) {

	raw := "{\n  \"schema\": 1,\n  \"objective\": \"\",\n  \"current_state\": \"Final deployment remains pending.\",\n  \"requirements\": [\n    \"Project name: ORCHID-731\",\n    \"Database port: 15432\",\n    \"Configuration path: /srv/orchid/config.yaml\",\n    \"Record ID: 0923189b18\"\n  ],\n  \"decisions\": [],\n  \"important_facts\": [\n    \"Project name: ORCHID-731\",\n    \"Database port: 15432\",\n    \"Configuration path: /srv/orchid/config.yaml\",\n    \"Record ID: 0923189b18\",\n    \"Final deployment remains pending\",\n    \"All historical diagnostic records (0000 to 0549) indicate service inspection and configuration review with no additional action required\"\n  ],\n  \"completed_tasks\": [],\n  \"pending_tasks\": [\n    \"Final deployment of ORCHID-731 project\"\n  ],\n  \"files_and_identifiers\": [\n    \"/srv/orchid/config.yaml\",\n    \"Record ID: 0923189b18\"\n  ],\n  \"tool_results\": [],\n  \"known_errors\": [],\n  \"test_results\": [],\n  \"constraints\": [\n    \"Final deployment remains pending\",\n    \"No additional action required based on historical diagnostic records\"\n  ]\n}"

	summary, err := decodeACMSummary(raw)

	if err != nil {
		t.Fatal(err)
	}

	if summary.Objective !=
		"No explicit objective established in this historical context." {

		t.Fatal("missing neutral objective normalization")
	}

	encoded, err := json.Marshal(summary)

	if err != nil {
		t.Fatal(err)
	}

	for _, expected := range []string{
		"ORCHID-731",
		"15432",
		"/srv/orchid/config.yaml",
		"Final deployment remains pending",
	} {

		if !strings.Contains(
			string(encoded),
			expected,
		) {
			t.Fatalf(
				"historical fact lost: %s",
				expected,
			)
		}
	}

	t.Log("Actual GPU-generated summary accepted")
	t.Log("All required historical facts preserved")
	t.Log("Absent objective handled without invention")
}

func TestACMEmptySummaryStillRejected(t *testing.T) {

	cases := []string{
		`{"schema":1,"objective":"","current_state":""}`,
		`{"schema":1,"objective":"","current_state":"Unknown"}`,
		`{"schema":9,"objective":"Known","current_state":"Known"}`,
		`{"schema":1,"objective":"Known","current_state":""}`,
		`{"schema":1,"objective":"","current_state":"Unknown","important_facts":[" "]}`,
	}

	for i, raw := range cases {

		if _, err := decodeACMSummary(raw); err == nil {

			t.Fatalf(
				"invalid summary accepted: %d",
				i,
			)
		}
	}
}

func TestACMFailureTelemetryPrivacy(t *testing.T) {

	reason := acmSafeFailureReason(
		fmt.Errorf(
			"private conversation content must not appear",
		),
	)

	if reason != "other_compaction_failure" {
		t.Fatal("unexpected failure classification")
	}

	reason = acmSafeFailureReason(
		fmt.Errorf("incomplete ACM summary"),
	)

	if reason != "incomplete_summary" {
		t.Fatal("known failure was not classified")
	}
}
