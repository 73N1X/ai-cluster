package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type openAIStreamOptions struct {
	IncludeUsage bool `json:"include_usage,omitempty"`
}

type openAIChatRequest struct {
	StreamOptions *openAIStreamOptions `json:"stream_options,omitempty"`

	Model    string               `json:"model"`
	Messages []openAIMessageInput `json:"messages"`

	Tools []protocol.InferenceTool `json:"tools,omitempty"`

	ToolChoice string `json:"tool_choice,omitempty"`

	ParallelToolCalls *bool `json:"parallel_tool_calls,omitempty"`

	Temperature         *float64 `json:"temperature,omitempty"`
	MaxTokens           *int     `json:"max_tokens,omitempty"`
	MaxCompletionTokens *int     `json:"max_completion_tokens,omitempty"`

	Stream bool `json:"stream,omitempty"`
	N      *int `json:"n,omitempty"`
}

func openAIChatCompletions(
	w http.ResponseWriter,
	r *http.Request,
) {
	r.Body = http.MaxBytesReader(w, r.Body, protocol.MaxInferenceRequestJSONBytes)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request openAIChatRequest

	if err := decoder.Decode(&request); err != nil {
		logOpenAIDecodeError(err)
		openAIError(w, 400,
			"Invalid or unsupported chat request",
			"invalid_request_error", "invalid_request")
		return
	}

	if decoder.Decode(new(any)) != io.EOF {
		openAIError(w, 400,
			"Invalid request body",
			"invalid_request_error", "invalid_request")
		return
	}

	messages, err := normalizeOpenAIMessages(
		request.Messages,
	)

	if err != nil {
		openAIError(w, 400, err.Error(),
			"invalid_request_error", "invalid_parameter")
		return
	}

	if request.StreamOptions != nil && !request.Stream {
		openAIError(w, 400,
			"stream_options requires streaming",
			"invalid_request_error", "invalid_parameter")
		return
	}

	if request.N != nil && *request.N != 1 {
		openAIError(w, 400,
			"Only n=1 is supported",
			"invalid_request_error", "unsupported_parameter")
		return
	}

	if request.MaxTokens != nil &&
		request.MaxCompletionTokens != nil {

		openAIError(w, 400,
			"Specify only one generation token limit",
			"invalid_request_error", "invalid_parameter")
		return
	}

	if masterModelCatalog == nil {
		openAIError(w, 503,
			"Model catalog unavailable",
			"server_error", "catalog_unavailable")
		return
	}

	distribution := masterModelDistribution(request.Model)

	if distribution == nil {
		openAIError(w, 404,
			"Model not found",
			"invalid_request_error", "model_not_found")
		return
	}

	temperature := 0.7
	maxTokens := 256

	if request.Temperature != nil {
		temperature = *request.Temperature
	}

	if request.MaxTokens != nil {
		maxTokens = *request.MaxTokens
	}

	if request.MaxCompletionTokens != nil {
		maxTokens = *request.MaxCompletionTokens
	}

	contextTokens := openAIContextLimitForRequest(
		&protocol.InferenceRequest{
			Messages:          messages,
			Tools:             request.Tools,
			ToolChoice:        request.ToolChoice,
			ParallelToolCalls: request.ParallelToolCalls,
			MaxTokens:         maxTokens,
		},
	)

	if distribution.ContextTokens < contextTokens {
		contextTokens = distribution.ContextTokens
	}

	inference := &protocol.InferenceRequest{
		Stream:   request.Stream,
		Messages: messages,

		Tools:             request.Tools,
		ToolChoice:        request.ToolChoice,
		ParallelToolCalls: request.ParallelToolCalls,

		ContextTokens: contextTokens,
		MaxTokens:     maxTokens,
		Temperature:   temperature,
	}

	if strings.HasPrefix(r.UserAgent(), "Kilo-Code/") {
		logOpenAIRequestMetrics(inference)
	}

	if err := protocol.ValidateInferenceRequest(inference); err != nil {
		openAIError(w, 400, err.Error(),
			"invalid_request_error", "invalid_parameter")
		return
	}

	controller := http.NewResponseController(w)

	if err := controller.SetWriteDeadline(
		time.Now().Add(13 * time.Minute),
	); err != nil {
		openAIError(w, 500,
			"Unable to configure inference deadline",
			"server_error", "deadline_unavailable")
		return
	}

	// Compact before public response delivery begins.
	// The internal summary is never streamed to the client.
	if acmCompactionEnabled() {

		compactor := masterModelDistribution(
			acmCompactorModelID(request.Model),
		)

		acmCtx := context.WithValue(
			r.Context(),
			acmOwnerContextKey{},
			hashSecret(strings.TrimPrefix(
				r.Header.Get("Authorization"),
				"Bearer ",
			)),
		)

		inference = tryAutomaticACMCompaction(
			acmCtx,
			inference,
			distribution,
			compactor,
			runACMInference,
		)
	}

	if r.Context().Err() != nil {
		return
	}

	job, admissionErr := admitInferenceJob(
		r.Context(),
		inferenceAdmissionRequest{
			WorkerID:  "auto",
			ModelID:   request.Model,
			Inference: inference,
		},
	)

	if admissionErr != nil {
		switch admissionErr.Status {
		case 409:
			openAIError(w, 503,
				"No eligible inference resources available",
				"server_error", "worker_unavailable")

		case 400:
			openAIError(w, 400,
				admissionErr.Message,
				"invalid_request_error", "invalid_parameter")

		default:
			openAIError(w, 503,
				"Inference service unavailable",
				"server_error", "inference_unavailable")
		}
		return
	}

	defer requestInferenceCancellation(job)

	if request.Stream {
		includeUsage := request.StreamOptions != nil &&
			request.StreamOptions.IncludeUsage

		serveOpenAIStream(
			w, r, job, includeUsage,
		)
		return
	}

	ctx, cancel := context.WithDeadline(
		r.Context(), job.ExpiresAt,
	)
	defer cancel()

	result, err := awaitOpenAIInference(ctx, job.ID)

	if err != nil {
		if r.Context().Err() != nil {
			return
		}

		if ctx.Err() != nil {
			openAIError(w, 504,
				"Inference deadline exceeded",
				"server_error", "inference_timeout")
			return
		}

		if isOpenAIContextExceeded(err) {

			w.Header().Set("Cache-Control", "no-store")

			respond(w, 400,
				openAIContextErrorPayload(),
			)

			return
		}

		openAIError(w, 502,
			"Inference execution failed",
			"server_error", "inference_failed")
		return
	}

	message := openAIInferenceMessage(result)

	respond(w, 200, map[string]any{
		"id":      "chatcmpl-" + job.ID,
		"object":  "chat.completion",
		"created": job.CreatedAt.Unix(),
		"model":   job.ModelID,

		"choices": []map[string]any{
			{
				"index":         0,
				"message":       message,
				"finish_reason": result.FinishReason,
				"logprobs":      nil,
			},
		},

		"usage": map[string]int{
			"prompt_tokens":     result.PromptTokens,
			"completion_tokens": result.GeneratedTokens,
			"total_tokens": result.PromptTokens +
				result.GeneratedTokens,
		},
	})
}

func awaitOpenAIInference(
	ctx context.Context,
	jobID string,
) (*protocol.InferenceResult, error) {

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		var status protocol.JobStatus
		var payload sql.NullString

		err := db.QueryRowContext(ctx, `
            SELECT status, result
            FROM jobs
            WHERE id = ?
            AND type = ?
        `, jobID, protocol.JobInference).Scan(
			&status, &payload,
		)

		if err != nil {
			return nil, err
		}

		switch status {
		case protocol.JobCompleted:
			if !payload.Valid ||
				len(payload.String) > protocol.MaxInferenceResultJSONBytes {

				return nil, fmt.Errorf("invalid stored result")
			}

			var result protocol.JobResult

			if err := json.Unmarshal(
				[]byte(payload.String), &result,
			); err != nil {
				return nil, err
			}

			if result.JobID != jobID ||
				result.Status != protocol.JobCompleted ||
				result.Inference == nil {

				return nil, fmt.Errorf("invalid inference result")
			}

			return result.Inference, nil

		case protocol.JobFailed:
			return nil, storedInferenceFailure(
				jobID, payload.String,
			)

		case protocol.JobExpired:
			return nil, fmt.Errorf("inference terminated")

		case protocol.JobQueued,
			protocol.JobDispatched,
			protocol.JobRunning:

		default:
			return nil, fmt.Errorf("unexpected job state")
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()

		case <-ticker.C:
		}
	}
}
