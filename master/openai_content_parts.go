package main

import (
	"ai-cluster/protocol"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

type openAIContentPart struct {
	Type string  `json:"type"`
	Text *string `json:"text"`
}

type openAIMessageInput struct {
	Role       string                       `json:"role"`
	Content    json.RawMessage              `json:"content"`
	ToolCallID string                       `json:"tool_call_id,omitempty"`
	ToolCalls  []protocol.InferenceToolCall `json:"tool_calls,omitempty"`
}

func normalizeOpenAIContent(
	raw json.RawMessage,
) (string, error) {

	raw = bytes.TrimSpace(raw)

	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return "", nil
	}

	if !utf8.Valid(raw) {
		return "", fmt.Errorf("invalid content encoding")
	}

	switch raw[0] {

	case '"':
		var content string

		if err := json.Unmarshal(raw, &content); err != nil {
			return "", err
		}

		if len(content) > protocol.MaxInferencePromptBytes {
			return "", fmt.Errorf("message content exceeds limit")
		}

		return content, nil

	case '[':
		var parts []openAIContentPart

		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()

		if err := decoder.Decode(&parts); err != nil {
			return "", fmt.Errorf("unsupported content part structure")
		}

		if decoder.Decode(new(any)) != io.EOF {
			return "", fmt.Errorf("invalid content parts")
		}

		if len(parts) > 1024 {
			return "", fmt.Errorf("too many content parts")
		}

		var content strings.Builder

		for _, part := range parts {
			if part.Type != "text" || part.Text == nil {
				return "", fmt.Errorf("only text content parts are supported")
			}

			if len(*part.Text) >
				protocol.MaxInferencePromptBytes-content.Len() {
				return "", fmt.Errorf("message content exceeds limit")
			}

			content.WriteString(*part.Text)
		}

		return content.String(), nil

	default:
		return "", fmt.Errorf("unsupported message content")
	}
}

func normalizeOpenAIMessages(
	messages []openAIMessageInput,
) ([]protocol.InferenceMessage, error) {

	if len(messages) > protocol.MaxInferenceMessages {
		return nil, fmt.Errorf("too many inference messages")
	}

	normalized := make(
		[]protocol.InferenceMessage, 0, len(messages),
	)

	totalBytes := 0

	for i, message := range messages {

		content, err := normalizeOpenAIContent(
			message.Content,
		)

		if err != nil {
			return nil, fmt.Errorf(
				"messages[%d]: %w", i, err,
			)
		}

		if len(content) >
			protocol.MaxInferencePromptBytes-totalBytes {
			return nil, fmt.Errorf("conversation exceeds input limit")
		}

		totalBytes += len(content)

		normalized = append(
			normalized,
			protocol.InferenceMessage{
				Role:       message.Role,
				Content:    content,
				ToolCallID: message.ToolCallID,
				ToolCalls:  message.ToolCalls,
			},
		)
	}

	return normalized, nil
}
