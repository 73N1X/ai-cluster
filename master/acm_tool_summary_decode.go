package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

func normalizeACMToolSummaryJSON(
	raw string,
) (string, error) {

	invalid := func() (string, error) {

		return "", fmt.Errorf(
			"invalid ACM summary structure",
		)
	}

	var object map[string]json.RawMessage

	if err := json.Unmarshal(
		[]byte(raw), &object,
	); err != nil || object == nil {

		return invalid()
	}

	field, exists := object["tool_results"]

	if !exists {
		return raw, nil
	}

	if strings.TrimSpace(string(field)) == "null" {
		return raw, nil
	}

	var entries []json.RawMessage

	if err := json.Unmarshal(
		field, &entries,
	); err != nil || len(entries) > 128 {

		return invalid()
	}

	normalized := make(
		[]string, 0, len(entries),
	)

	changed := false

	for _, entry := range entries {

		entryText := strings.TrimSpace(
			string(entry),
		)

		var text string

		if strings.HasPrefix(entryText, `"`) {

			if err := json.Unmarshal(
				entry, &text,
			); err != nil {

				return invalid()
			}

		} else {

			var fields map[string]json.RawMessage

			if err := json.Unmarshal(
				entry, &fields,
			); err != nil || len(fields) != 2 {

				return invalid()
			}

			var callID string
			var result string

			if err := json.Unmarshal(
				fields["tool_call_id"], &callID,
			); err != nil {

				return invalid()
			}

			if err := json.Unmarshal(
				fields["result"], &result,
			); err != nil {

				return invalid()
			}

			if !acmSummaryToolIDPattern.MatchString(callID) ||
				strings.TrimSpace(result) == "" {

				return invalid()
			}

			text = "Tool call: " + callID +
				"\nResult: " + result

			changed = true
		}

		if len(text) > 4096 {

			return "", fmt.Errorf(
				"ACM summary item exceeds limit",
			)
		}

		normalized = append(normalized, text)
	}

	if !changed {
		return raw, nil
	}

	encoded, err := json.Marshal(normalized)

	if err != nil {
		return "", err
	}

	object["tool_results"] = encoded

	output, err := json.Marshal(object)

	if err != nil {
		return "", err
	}

	if len(output) > acmSummaryMaxBytes {

		return "", fmt.Errorf(
			"invalid ACM summary size",
		)
	}

	return string(output), nil
}

var acmSummaryToolIDPattern = regexp.MustCompile(
	`^[a-zA-Z0-9_-]{1,128}$`,
)
