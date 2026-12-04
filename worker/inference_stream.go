package main

import (
	"ai-cluster/protocol"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode/utf8"
)

const maxNativeStreamBytes = 16 * 1024 * 1024

type inferenceDeltaSink func(string) error

type inferenceDeltaContextKey struct{}

func withInferenceDeltaSink(
	ctx context.Context,
	sink inferenceDeltaSink,
) context.Context {
	return context.WithValue(
		ctx, inferenceDeltaContextKey{}, sink,
	)
}

func (c *inferenceClient) streamCompletion(
	ctx context.Context,
	payload inferenceChatRequest,
) (inferenceChatResponse, error) {

	var response inferenceChatResponse

	sink, ok := ctx.Value(
		inferenceDeltaContextKey{},
	).(inferenceDeltaSink)

	if !ok || sink == nil {
		return response, fmt.Errorf("stream transport unavailable")
	}

	payload.Stream = true

	body := struct {
		inferenceChatRequest

		StreamOptions struct {
			IncludeUsage bool `json:"include_usage"`
		} `json:"stream_options"`
	}{
		inferenceChatRequest: payload,
	}

	body.StreamOptions.IncludeUsage = true

	raw, err := json.Marshal(body)
	if err != nil {
		return response, err
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.baseURL+"/v1/chat/completions",
		bytes.NewReader(raw),
	)

	if err != nil {
		return response, err
	}

	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Accept-Encoding", "identity")

	resp, err := c.client.Do(req)
	if err != nil {
		return response, err
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return response, readNativeInferenceError(
			resp.StatusCode,
			resp.Body,
		)
	}

	mediaType, _, err := mime.ParseMediaType(
		resp.Header.Get("Content-Type"),
	)

	if err != nil || mediaType != "text/event-stream" {
		return response, fmt.Errorf("invalid native stream content type")
	}

	return readNativeInferenceStream(ctx, resp.Body, sink)
}

func readNativeInferenceStream(
	ctx context.Context,
	reader io.Reader,
	sink inferenceDeltaSink,
) (inferenceChatResponse, error) {

	var response inferenceChatResponse

	if sink == nil {
		return response, fmt.Errorf("missing stream consumer")
	}

	limited := &io.LimitedReader{
		R: reader,
		N: maxNativeStreamBytes + 1,
	}

	scanner := bufio.NewScanner(limited)

	scanner.Buffer(
		make([]byte, 4096),
		protocol.MaxInferenceStreamFrameBytes,
	)

	var text strings.Builder
	var toolAccumulator protocol.InferenceToolStreamAccumulator
	var toolSeen bool

	toolSink, _ := ctx.Value(
		inferenceToolDeltaContextKey{},
	).(inferenceToolDeltaSink)
	var event strings.Builder
	var finishReason string

	var usageSeen, timingsSeen bool
	frames := 0

	for scanner.Scan() {

		if err := ctx.Err(); err != nil {
			return response, err
		}

		line := scanner.Text()

		if strings.HasPrefix(line, ":") {
			continue
		}

		if strings.HasPrefix(line, "data:") {

			part := strings.TrimPrefix(line, "data:")
			part = strings.TrimPrefix(part, " ")

			if event.Len()+len(part)+1 >
				protocol.MaxInferenceStreamFrameBytes {

				return response, fmt.Errorf("stream frame too large")
			}

			if event.Len() != 0 {
				event.WriteByte('\n')
			}

			event.WriteString(part)
			continue
		}

		if line != "" || event.Len() == 0 {
			continue
		}

		data := event.String()

		if limited.N <= 0 {
			return response, fmt.Errorf(
				"native stream size limit exceeded",
			)
		}

		if !utf8.ValidString(data) {
			return response, fmt.Errorf(
				"invalid native stream encoding",
			)
		}
		event.Reset()

		frames++

		if frames > protocol.MaxInferenceStreamFrames {
			return response, fmt.Errorf("stream frame limit exceeded")
		}

		if data == "[DONE]" {

			if !usageSeen || !timingsSeen ||
				finishReason == "" ||
				(strings.TrimSpace(text.String()) == "" &&
					!toolSeen) {

				return response, fmt.Errorf("incomplete native stream")
			}

			calls, err := toolAccumulator.Calls()

			if err != nil {
				return response, err
			}

			if (len(calls) != 0) != (finishReason == "tool_calls") {
				return response, fmt.Errorf(
					"inconsistent streamed tool finish reason",
				)
			}

			// Reconstruct the existing response representation.
			// The normal completion validator handles token accounting.
			final, err := json.Marshal(map[string]any{
				"choices": []map[string]any{
					{
						"message": map[string]any{
							"role":       "assistant",
							"content":    text.String(),
							"tool_calls": calls,
						},
						"finish_reason": finishReason,
					},
				},
			})

			if err != nil {
				return response, err
			}

			if err := json.Unmarshal(final, &response); err != nil {
				return response, err
			}

			return response, nil
		}

		var chunk struct {
			Choices []struct {
				Index int `json:"index"`

				Delta struct {
					Role             string                            `json:"role"`
					Content          string                            `json:"content"`
					ReasoningContent string                            `json:"reasoning_content"`
					ToolCalls        []protocol.InferenceToolCallDelta `json:"tool_calls"`
				} `json:"delta"`

				FinishReason *string `json:"finish_reason"`
			} `json:"choices"`

			Usage   json.RawMessage `json:"usage"`
			Timings json.RawMessage `json:"timings"`
			Error   json.RawMessage `json:"error"`
		}

		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return response, fmt.Errorf("invalid native stream JSON")
		}

		if len(chunk.Error) != 0 &&
			string(chunk.Error) != "null" {

			return response, classifyNativeInferenceError(
				http.StatusBadRequest,
				chunk.Error,
			)
		}

		if len(chunk.Choices) > 1 {
			return response, fmt.Errorf("unexpected stream choice count")
		}

		for _, choice := range chunk.Choices {

			if choice.Index != 0 ||
				finishReason != "" {

				return response, fmt.Errorf("unexpected stream choice")
			}

			delta := choice.Delta

			if delta.Role != "" && delta.Role != "assistant" {
				return response, fmt.Errorf("invalid stream role")
			}

			if delta.ReasoningContent != "" {
				return response, fmt.Errorf("unsupported reasoning delta")
			}

			if delta.Content != "" {

				if !utf8.ValidString(delta.Content) ||
					len(delta.Content) > protocol.MaxInferenceDeltaBytes ||
					text.Len()+len(delta.Content) >
						protocol.MaxInferenceOutputBytes {

					return response, fmt.Errorf("invalid stream content")
				}

				observeInferenceOutput(ctx)
				if err := sink(delta.Content); err != nil {
					return response, err
				}

				text.WriteString(delta.Content)
			}

			if len(delta.ToolCalls) != 0 {

				if toolSink == nil {
					return response, fmt.Errorf(
						"tool stream transport unavailable",
					)
				}

				for _, call := range delta.ToolCalls {

					if err := toolAccumulator.Apply(call); err != nil {
						return response, err
					}

					observeInferenceOutput(ctx)
					if err := toolSink(
						[]protocol.InferenceToolCallDelta{call},
					); err != nil {
						return response, err
					}
				}

				toolSeen = true
			}

			if choice.FinishReason != nil {

				switch *choice.FinishReason {
				case "stop", "length", "tool_calls":
					finishReason = *choice.FinishReason

				default:
					return response, fmt.Errorf(
						"unsupported stream finish reason",
					)
				}
			}
		}

		if len(chunk.Usage) != 0 &&
			string(chunk.Usage) != "null" {

			if usageSeen || finishReason == "" {
				return response, fmt.Errorf("unexpected stream usage")
			}

			if err := json.Unmarshal(
				chunk.Usage, &response.Usage,
			); err != nil {
				return response, err
			}

			usageSeen = true
		}

		if len(chunk.Timings) != 0 &&
			string(chunk.Timings) != "null" {

			if timingsSeen || finishReason == "" {
				return response, fmt.Errorf(
					"unexpected native stream timings",
				)
			}

			if err := json.Unmarshal(
				chunk.Timings, &response.Timings,
			); err != nil {
				return response, err
			}

			timingsSeen = true
		}
	}

	if err := scanner.Err(); err != nil {
		return response, err
	}

	if limited.N <= 0 {
		return response, fmt.Errorf("native stream size limit exceeded")
	}

	return response, fmt.Errorf("native stream ended without DONE")
}
