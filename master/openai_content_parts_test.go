package main

import (
	"encoding/json"
	"strings"
	"testing"

	"ai-cluster/protocol"
)

func TestNormalizeOpenAIContent(t *testing.T) {

	cases := []struct {
		name    string
		raw     string
		want    string
		invalid bool
	}{
		{
			name: "plain text",
			raw:  `"Hi"`,
			want: "Hi",
		},
		{
			name: "Kilo Code text part",
			raw:  `[{"type":"text","text":"Hi"}]`,
			want: "Hi",
		},
		{
			name: "multiple text parts",
			raw:  `[{"type":"text","text":"Hello "},{"type":"text","text":"world"}]`,
			want: "Hello world",
		},
		{
			name: "null assistant content",
			raw:  `null`,
			want: "",
		},
		{
			name: "empty text",
			raw:  `""`,
			want: "",
		},
		{
			name:    "unsupported image",
			raw:     `[{"type":"image_url","image_url":{"url":"https://example.com/image.png"}}]`,
			invalid: true,
		},
		{
			name:    "unsupported audio",
			raw:     `[{"type":"input_audio"}]`,
			invalid: true,
		},
		{
			name:    "missing text",
			raw:     `[{"type":"text"}]`,
			invalid: true,
		},
		{
			name:    "unknown field",
			raw:     `[{"type":"text","text":"Hi","unknown":true}]`,
			invalid: true,
		},
		{
			name:    "invalid content object",
			raw:     `{"text":"Hi"}`,
			invalid: true,
		},
		{
			name: "oversized content",
			raw: `"` + strings.Repeat(
				"a", protocol.MaxInferencePromptBytes+1,
			) + `"`,
			invalid: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			got, err := normalizeOpenAIContent(
				json.RawMessage(tc.raw),
			)

			if tc.invalid {
				if err == nil {
					t.Fatal("Invalid content accepted")
				}
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if got != tc.want {
				t.Fatalf(
					"got %q, want %q",
					got, tc.want,
				)
			}
		})
	}
}

func TestOpenAIContentPartsRequest(t *testing.T) {

	raw := `{
        "model": "qwen3-4b-instruct-2507-q4_k_m",
        "messages": [
            {
                "role": "system",
                "content": "You are a coding assistant."
            },
            {
                "role": "user",
                "content": [
                    {"type":"text","text":"Hi"}
                ]
            }
        ],
        "stream": true,
        "max_tokens": 512
    }`

	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()

	var request openAIChatRequest

	if err := decoder.Decode(&request); err != nil {
		t.Fatal(err)
	}

	messages, err := normalizeOpenAIMessages(
		request.Messages,
	)

	if err != nil {
		t.Fatal(err)
	}

	if len(messages) != 2 ||
		messages[1].Content != "Hi" {
		t.Fatal("Incorrect message normalization")
	}

	inference := &protocol.InferenceRequest{
		Messages:      messages,
		Stream:        true,
		ContextTokens: 4096,
		MaxTokens:     512,
		Temperature:   0.7,
	}

	if err := protocol.ValidateInferenceRequest(
		inference,
	); err != nil {
		t.Fatal(err)
	}

	t.Log("Content parts request accepted")
}
