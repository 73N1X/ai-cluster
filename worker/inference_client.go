package main

import (
	"ai-cluster/protocol"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strings"
	"time"
)

const inferenceHTTPResponseLimit = protocol.MaxInferenceResultJSONBytes

type inferenceClient struct {
	baseURL string
	apiKey  string
	client  *http.Client
}

func newInferenceClient(
	port int,
	apiKey string,
) (*inferenceClient, error) {

	if port < 1024 || port > 65535 ||
		!validSecret(apiKey) {
		return nil, fmt.Errorf(
			"invalid local inference endpoint",
		)
	}

	transport := &http.Transport{
		Proxy: nil,

		DialContext: (&net.Dialer{
			Timeout: 3 * time.Second,
		}).DialContext,

		DisableKeepAlives:      true,
		DisableCompression:     true,
		MaxResponseHeaderBytes: 16384,
	}

	client := &http.Client{
		Transport: transport,

		CheckRedirect: func(
			*http.Request,
			[]*http.Request,
		) error {
			return http.ErrUseLastResponse
		},
	}

	return &inferenceClient{
		baseURL: fmt.Sprintf(
			"http://127.0.0.1:%d", port,
		),

		apiKey: apiKey,
		client: client,
	}, nil
}

func (c *inferenceClient) request(
	ctx context.Context,
	method string,
	path string,
	payload any,
) (int, []byte, error) {

	var reader io.Reader

	if payload != nil {
		raw, err := json.Marshal(payload)

		if err != nil {
			return 0, nil, err
		}

		reader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		method,
		c.baseURL+path,
		reader,
	)

	if err != nil {
		return 0, nil, err
	}

	req.Header.Set(
		"Authorization",
		"Bearer "+c.apiKey,
	)

	req.Header.Set(
		"Accept", "application/json",
	)

	req.Header.Set(
		"Accept-Encoding", "identity",
	)

	if payload != nil {
		req.Header.Set(
			"Content-Type", "application/json",
		)
	}

	resp, err := c.client.Do(req)

	if err != nil {
		return 0, nil, err
	}

	defer resp.Body.Close()

	raw, err := io.ReadAll(
		io.LimitReader(
			resp.Body,
			inferenceHTTPResponseLimit+1,
		),
	)

	if err != nil {
		return resp.StatusCode, nil, err
	}

	if len(raw) > inferenceHTTPResponseLimit {
		return resp.StatusCode, nil, fmt.Errorf(
			"inference response exceeded size limit",
		)
	}

	return resp.StatusCode, raw, nil
}

func (c *inferenceClient) health(
	ctx context.Context,
) (bool, error) {

	ctx, cancel := context.WithTimeout(
		ctx, 3*time.Second,
	)

	defer cancel()

	status, raw, err := c.request(
		ctx, http.MethodGet, "/health", nil,
	)

	if err != nil {
		return false, err
	}

	if status == http.StatusServiceUnavailable {
		return false, nil
	}

	if status != http.StatusOK {
		return false, fmt.Errorf(
			"inference health HTTP %d", status,
		)
	}

	var response struct {
		Status string `json:"status"`
	}

	if err := json.Unmarshal(
		raw, &response,
	); err != nil {
		return false, err
	}

	return response.Status == "ok", nil
}

type inferenceChatMessage = protocol.InferenceMessage

type inferenceChatRequest struct {
	Model string `json:"model"`

	Messages []inferenceChatMessage `json:"messages"`

	Tools []protocol.InferenceTool `json:"tools,omitempty"`

	ToolChoice string `json:"tool_choice,omitempty"`

	ParallelToolCalls *bool `json:"parallel_tool_calls,omitempty"`

	MaxTokens   int     `json:"max_tokens"`
	Temperature float64 `json:"temperature"`

	Stream bool `json:"stream"`
}

type inferenceChatResponse struct {
	Choices []struct {
		Message      inferenceChatMessage `json:"message"`
		FinishReason string               `json:"finish_reason"`
	} `json:"choices"`

	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`

	Timings struct {
		PromptMS    float64 `json:"prompt_ms"`
		PredictedMS float64 `json:"predicted_ms"`

		PromptPerSecond    float64 `json:"prompt_per_second"`
		PredictedPerSecond float64 `json:"predicted_per_second"`
	} `json:"timings"`
}

func validInferenceMetric(value float64) bool {
	return !math.IsNaN(value) &&
		!math.IsInf(value, 0) &&
		value >= 0 &&
		value <= 1e9
}

func (c *inferenceClient) complete(
	ctx context.Context,
	modelID string,
	runtimeID string,
	request *protocol.InferenceRequest,
) (result protocol.InferenceResult, resultErr error) {

	if err := protocol.ValidateInferenceRequest(
		request,
	); err != nil {
		return result, err
	}

	payload := inferenceChatRequest{
		Model: modelID,

		Messages: protocol.InferenceMessages(request),

		Tools:             request.Tools,
		ToolChoice:        request.ToolChoice,
		ParallelToolCalls: request.ParallelToolCalls,

		MaxTokens:   request.MaxTokens,
		Temperature: request.Temperature,

		Stream: false,
	}

	if request.BenchmarkProfile == "" {

		if err := c.preflightNativeContext(
			ctx,
			payload,
			request.ContextTokens,
		); err != nil {

			return result, err
		}
	}

	started := time.Now()

	attemptID := localInferenceAttempts.begin(
		modelID,
		runtimeID,
		request.Stream,
		request.BenchmarkProfile != "",
		started,
	)

	if attemptID != 0 {

		defer func() {

			localInferenceAttempts.finish(
				attemptID,
				result,
				resultErr,
				time.Now(),
			)
		}()

		ctx = withInferenceAttempt(
			ctx, attemptID,
		)
	}

	var response inferenceChatResponse

	if request.Stream {
		streamed, err := c.streamCompletion(ctx, payload)

		if err != nil {
			return result, err
		}

		response = streamed

	} else {

		status, raw, err := c.request(
			ctx,
			http.MethodPost,
			"/v1/chat/completions",
			payload,
		)

		if err != nil {
			return result, err
		}

		if status != http.StatusOK {
			return result, classifyNativeInferenceError(
				status, raw,
			)
		}

		if err := json.Unmarshal(
			raw, &response,
		); err != nil {
			return result, err
		}
	}

	elapsed := time.Since(started)

	if len(response.Choices) != 1 {
		return result, fmt.Errorf(
			"unexpected inference choice count",
		)
	}

	choice := response.Choices[0]

	text := choice.Message.Content

	if choice.Message.Role != "assistant" {
		return result, fmt.Errorf("invalid generated message role")
	}

	if err := protocol.ValidateInferenceOutput(
		request,
		text,
		choice.Message.ToolCalls,
		choice.FinishReason,
	); err != nil {

		if !request.Stream &&
			err.Error() == "required tool call missing" {

			return result, fmt.Errorf(
				"%w | %s",
				err,
				c.toolDiagnostics(ctx, payload, response),
			)
		}

		return result, err
	}

	usage := response.Usage

	if usage.PromptTokens <= 0 ||
		usage.CompletionTokens <= 0 ||
		usage.CompletionTokens > request.MaxTokens ||
		usage.PromptTokens > request.ContextTokens ||
		usage.TotalTokens != usage.PromptTokens+
			usage.CompletionTokens ||
		usage.TotalTokens > request.ContextTokens {
		return result, fmt.Errorf(
			"invalid inference token accounting",
		)
	}

	metrics := []float64{
		response.Timings.PromptMS,
		response.Timings.PredictedMS,
		response.Timings.PromptPerSecond,
		response.Timings.PredictedPerSecond,
	}

	for _, metric := range metrics {
		if !validInferenceMetric(metric) {
			return result, fmt.Errorf(
				"invalid inference timing metric",
			)
		}
	}

	result = protocol.InferenceResult{
		ModelID:   modelID,
		RuntimeID: runtimeID,

		Text:      text,
		ToolCalls: choice.Message.ToolCalls,

		ContextTokens: request.ContextTokens,

		PromptTokens:    usage.PromptTokens,
		GeneratedTokens: usage.CompletionTokens,

		GenerationMS: int64(
			response.Timings.PredictedMS,
		),

		DurationMS: elapsed.Milliseconds(),

		PromptTokensPerSecond: response.Timings.PromptPerSecond,

		TokensPerSecond: response.Timings.PredictedPerSecond,

		FinishReason: choice.FinishReason,
	}

	localInferenceUsage.record(
		result,
		request.BenchmarkProfile != "",
		time.Now(),
	)

	return result, nil
}

func (c *inferenceClient) verifyModel(
	ctx context.Context,
	modelID string,
) error {

	ctx, cancel := context.WithTimeout(
		ctx, 5*time.Second,
	)

	defer cancel()

	status, raw, err := c.request(
		ctx,
		http.MethodGet,
		"/v1/models",
		nil,
	)

	if err != nil {
		return err
	}

	if status != http.StatusOK {
		return fmt.Errorf(
			"inference model verification HTTP %d",
			status,
		)
	}

	var response struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}

	if err := json.Unmarshal(
		raw, &response,
	); err != nil {
		return err
	}

	if len(response.Data) != 1 ||
		response.Data[0].ID != modelID {
		return fmt.Errorf(
			"unexpected inference model identity",
		)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.baseURL+"/v1/chat/completions",
		strings.NewReader("{}"),
	)

	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)

	if err != nil {
		return err
	}

	resp.Body.Close()

	if resp.StatusCode != http.StatusUnauthorized &&
		resp.StatusCode != http.StatusForbidden {
		return fmt.Errorf(
			"local inference authentication not enforced",
		)
	}

	return nil
}
