package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type openAIStreamResult struct {
	result *protocol.InferenceResult
	err    error
}

func serveOpenAIStream(
	w http.ResponseWriter,
	r *http.Request,
	job *protocol.Job,
	includeUsage bool,
) {

	session := findInferenceStream(job.ID)

	if session == nil {
		openAIError(w, 502,
			"Inference stream unavailable",
			"server_error", "stream_unavailable")
		return
	}

	defer unregisterInferenceStream(job.ID, session)

	ctx, cancel := context.WithDeadline(
		r.Context(), job.ExpiresAt,
	)
	defer cancel()

	controller := http.NewResponseController(w)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("X-Accel-Buffering", "no")

	write := func(value any) error {

		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}

		if err := controller.SetWriteDeadline(
			time.Now().Add(10 * time.Second),
		); err != nil {
			return err
		}

		if _, err := fmt.Fprintf(
			w, "data: %s\n\n", raw,
		); err != nil {
			return err
		}

		return controller.Flush()
	}

	chunk := func(
		delta map[string]any,
		finish any,
	) map[string]any {

		result := map[string]any{
			"id":      "chatcmpl-" + job.ID,
			"object":  "chat.completion.chunk",
			"created": job.CreatedAt.Unix(),
			"model":   job.ModelID,
			"choices": []map[string]any{
				{
					"index":         0,
					"delta":         delta,
					"finish_reason": finish,
				},
			},
		}

		if includeUsage {
			result["usage"] = nil
		}

		return result
	}

	streamError := func(message string) {
		_ = write(map[string]any{
			"error": map[string]any{
				"message": message,
				"type":    "server_error",
				"code":    "stream_failed",
			},
		})
	}

	if err := write(chunk(
		map[string]any{
			"role":    "assistant",
			"content": "",
		},
		nil,
	)); err != nil {
		return
	}

	completed := make(chan openAIStreamResult, 1)

	go func() {
		result, err := awaitOpenAIInference(ctx, job.ID)

		completed <- openAIStreamResult{
			result: result,
			err:    err,
		}
	}()

	heartbeat := time.NewTicker(5 * time.Second)
	defer heartbeat.Stop()

	var delivered strings.Builder

	toolStream := &openAIToolStream{
		request: job.Inference,
	}

	sendDelta := func(
		delta protocol.InferenceStreamDelta,
	) error {

		payload := make(map[string]any)

		for _, call := range delta.ToolCalls {
			if err := toolStream.accept(call); err != nil {
				return err
			}
		}

		if delta.Content != "" {
			payload["content"] = delta.Content
		}

		if len(delta.ToolCalls) != 0 {
			payload["tool_calls"] = delta.ToolCalls
		}

		if err := write(chunk(payload, nil)); err != nil {
			return err
		}

		delivered.WriteString(delta.Content)
		return nil
	}

	for {
		select {
		case <-ctx.Done():
			return

		case <-session.done:
			streamError("Inference stream interrupted")
			return

		case delta := <-session.deltas:
			if err := sendDelta(delta); err != nil {
				streamError("Invalid or interrupted inference stream")
				return
			}

		case <-heartbeat.C:

			if err := controller.SetWriteDeadline(
				time.Now().Add(10 * time.Second),
			); err != nil {
				return
			}

			if _, err := fmt.Fprint(
				w, ": keepalive\n\n",
			); err != nil {
				return
			}

			if err := controller.Flush(); err != nil {
				return
			}

		case final := <-completed:

			if final.err != nil || final.result == nil {

				if isOpenAIContextExceeded(final.err) {
					_ = write(openAIContextErrorPayload())
					return
				}

				streamError("Inference execution failed")
				return
			}

			// Final result is submitted only after all
			// generated fragments have been acknowledged.

		drain:
			for {
				select {
				case delta := <-session.deltas:
					if err := sendDelta(delta); err != nil {
						streamError("Invalid or interrupted inference stream")
						return
					}

				default:
					break drain
				}
			}

			result := final.result

			if err := toolStream.verify(result); err != nil {
				streamError("Inference tool stream integrity failure")
				return
			}

			if delivered.String() != result.Text {
				streamError("Inference stream integrity failure")
				return
			}

			if err := write(chunk(
				map[string]any{},
				result.FinishReason,
			)); err != nil {
				return
			}

			if includeUsage {
				if err := write(map[string]any{
					"id":      "chatcmpl-" + job.ID,
					"object":  "chat.completion.chunk",
					"created": job.CreatedAt.Unix(),
					"model":   job.ModelID,

					"choices": []any{},

					"usage": map[string]int{
						"prompt_tokens":     result.PromptTokens,
						"completion_tokens": result.GeneratedTokens,
						"total_tokens": result.PromptTokens +
							result.GeneratedTokens,
					},
				}); err != nil {
					return
				}
			}

			if err := controller.SetWriteDeadline(
				time.Now().Add(10 * time.Second),
			); err != nil {
				return
			}

			if _, err := fmt.Fprint(
				w, "data: [DONE]\n\n",
			); err != nil {
				return
			}

			_ = controller.Flush()
			return
		}
	}
}
