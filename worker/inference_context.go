package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"
)

const nativeContextPreflightTimeout = 15 * time.Second

func validateNativeContextBudget(
	promptTokens int,
	contextTokens int,
	maxTokens int,
) error {

	if promptTokens <= 0 ||
		contextTokens <= 0 ||
		maxTokens <= 0 ||
		maxTokens >= contextTokens {

		return fmt.Errorf(
			"invalid native context accounting",
		)
	}

	if promptTokens > contextTokens-maxTokens {
		return errNativeContextExceeded
	}

	return nil
}

func (c *inferenceClient) countNativePromptTokens(
	ctx context.Context,
	payload inferenceChatRequest,
) (int, error) {

	ctx, cancel := context.WithTimeout(
		ctx,
		nativeContextPreflightTimeout,
	)

	defer cancel()

	status, raw, err := c.request(
		ctx,
		http.MethodPost,
		"/apply-template",
		payload,
	)

	if err != nil {
		return 0, fmt.Errorf(
			"native chat template request failed",
		)
	}

	if status != http.StatusOK {
		return 0, classifyNativeInferenceError(
			status, raw,
		)
	}

	var rendered struct {
		Prompt string `json:"prompt"`
	}

	if err := json.Unmarshal(
		raw, &rendered,
	); err != nil || rendered.Prompt == "" {

		return 0, fmt.Errorf(
			"invalid native chat template response",
		)
	}

	tokenizerRequest := struct {
		Content      string `json:"content"`
		AddSpecial   bool   `json:"add_special"`
		ParseSpecial bool   `json:"parse_special"`
		WithPieces   bool   `json:"with_pieces"`
	}{
		Content:      rendered.Prompt,
		AddSpecial:   true,
		ParseSpecial: true,
		WithPieces:   false,
	}

	status, raw, err = c.request(
		ctx,
		http.MethodPost,
		"/tokenize",
		tokenizerRequest,
	)

	if err != nil {
		return 0, fmt.Errorf(
			"native tokenizer request failed",
		)
	}

	if status != http.StatusOK {
		return 0, classifyNativeInferenceError(
			status, raw,
		)
	}

	var tokenized struct {
		Tokens []int `json:"tokens"`
	}

	if err := json.Unmarshal(
		raw, &tokenized,
	); err != nil || len(tokenized.Tokens) == 0 {

		return 0, fmt.Errorf(
			"invalid native tokenizer response",
		)
	}

	for _, token := range tokenized.Tokens {
		if token < 0 {
			return 0, fmt.Errorf(
				"invalid native token identifier",
			)
		}
	}

	return len(tokenized.Tokens), nil
}

func (c *inferenceClient) preflightNativeContext(
	ctx context.Context,
	payload inferenceChatRequest,
	contextTokens int,
) error {

	started := time.Now()

	promptTokens, err := c.countNativePromptTokens(
		ctx, payload,
	)

	if err != nil {
		return err
	}

	err = validateNativeContextBudget(
		promptTokens,
		contextTokens,
		payload.MaxTokens,
	)

	log.Printf(
		"Inference context preflight: prompt_tokens=%d | max_tokens=%d | context_tokens=%d | accepted=%t | duration_ms=%d",
		promptTokens,
		payload.MaxTokens,
		contextTokens,
		err == nil,
		time.Since(started).Milliseconds(),
	)

	return err
}
