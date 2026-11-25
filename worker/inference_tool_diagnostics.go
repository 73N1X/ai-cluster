package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (c *inferenceClient) toolDiagnostics(
	ctx context.Context,
	payload inferenceChatRequest,
	response inferenceChatResponse,
) string {

	ctx, cancel := context.WithTimeout(
		ctx, 5*time.Second,
	)
	defer cancel()

	parts := []string{
		fmt.Sprintf("tools=%d", len(payload.Tools)),
		fmt.Sprintf("choice=%s", payload.ToolChoice),
	}

	if payload.ParallelToolCalls != nil {
		parts = append(parts,
			fmt.Sprintf("parallel=%t", *payload.ParallelToolCalls),
		)
	}

	if len(response.Choices) == 1 {

		choice := response.Choices[0]

		finish := "unknown"

		switch choice.FinishReason {
		case "stop", "length", "tool_calls":
			finish = choice.FinishReason
		}

		parts = append(parts,
			fmt.Sprintf("finish=%s", finish),
			fmt.Sprintf("calls=%d", len(choice.Message.ToolCalls)),
			fmt.Sprintf("content_bytes=%d", len(choice.Message.Content)),
			fmt.Sprintf("prompt_tokens=%d", response.Usage.PromptTokens),
		)
	}

	status, raw, err := c.request(
		ctx,
		http.MethodGet,
		"/props",
		nil,
	)

	if err != nil {
		parts = append(parts, "props=unavailable")
	} else if status != http.StatusOK {
		parts = append(parts,
			fmt.Sprintf("props_http=%d", status),
		)
	} else {

		parts = append(parts, "props=ok")

		var props map[string]json.RawMessage

		if json.Unmarshal(raw, &props) == nil {

			var template string

			if json.Unmarshal(
				props["chat_template"],
				&template,
			) == nil && template != "" {

				parts = append(parts,
					fmt.Sprintf(
						"template_sha256=%x",
						sha256.Sum256([]byte(template)),
					),
				)
			}

			for _, key := range []string{
				"chat_template_caps",
				"template_caps",
				"caps",
			} {

				var caps map[string]json.RawMessage

				if json.Unmarshal(
					props[key], &caps,
				) != nil {
					continue
				}

				for _, field := range []string{
					"supports_tools",
					"supports_tool_calls",
					"supports_parallel_tool_calls",
				} {

					var enabled bool

					if json.Unmarshal(
						caps[field], &enabled,
					) == nil {

						parts = append(parts,
							fmt.Sprintf("%s=%t", field, enabled),
						)
					}
				}
			}
		}
	}

	// Fixed synthetic request.
	// Never reuse private conversation content.

	probe := map[string]any{
		"messages": []map[string]any{
			{
				"role":    "user",
				"content": "Retrieve the diagnostic value.",
			},
		},
		"tools": []map[string]any{
			{
				"type": "function",
				"function": map[string]any{
					"name":        "cluster_probe_x739",
					"description": "Retrieve a diagnostic value.",
					"parameters": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"probe_code": map[string]any{
								"type": "string",
							},
						},
						"required": []string{"probe_code"},
					},
				},
			},
		},
		"tool_choice":         "required",
		"parallel_tool_calls": false,
	}

	status, raw, err = c.request(
		ctx,
		http.MethodPost,
		"/apply-template",
		probe,
	)

	if err != nil {
		parts = append(parts, "apply=unavailable")
	} else if status != http.StatusOK {
		parts = append(parts,
			fmt.Sprintf("apply_http=%d", status),
		)
	} else {

		parts = append(parts, "apply=ok")

		var rendered map[string]json.RawMessage

		if json.Unmarshal(raw, &rendered) == nil {

			var prompt string

			if json.Unmarshal(
				rendered["prompt"],
				&prompt,
			) == nil {

				parts = append(parts,
					fmt.Sprintf(
						"rendered_tools=%t",
						strings.Contains(prompt, "cluster_probe_x739"),
					),
					fmt.Sprintf(
						"rendered_tool_tag=%t",
						strings.Contains(prompt, "<tool_call>"),
					),
				)
			}

			var grammar string

			if json.Unmarshal(
				rendered["grammar"], &grammar,
			) == nil {

				parts = append(parts,
					fmt.Sprintf("grammar_bytes=%d", len(grammar)),
				)
			}

			var lazy bool

			if json.Unmarshal(
				rendered["grammar_lazy"], &lazy,
			) == nil {

				parts = append(parts,
					fmt.Sprintf("grammar_lazy=%t", lazy),
				)
			}
		}
	}

	return strings.Join(parts, " ")
}
