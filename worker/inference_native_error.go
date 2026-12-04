package main

import (
	"ai-cluster/protocol"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

const maxNativeErrorBytes = 16 * 1024

var errNativeContextExceeded = errors.New(
	protocol.InferenceContextExceededError,
)

type nativeInferenceErrorBody struct {
	Type string `json:"type"`

	Error *struct {
		Type string `json:"type"`
	} `json:"error"`
}

func classifyNativeInferenceError(
	status int,
	raw []byte,
) error {

	fallback := fmt.Errorf(
		"native inference HTTP %d", status,
	)

	if status != http.StatusBadRequest ||
		len(raw) == 0 ||
		len(raw) > maxNativeErrorBytes {

		return fallback
	}

	var body nativeInferenceErrorBody

	if err := json.Unmarshal(raw, &body); err != nil {
		return fallback
	}

	errorType := body.Type

	if body.Error != nil {
		errorType = body.Error.Type
	}

	if errorType == "exceed_context_size_error" {
		return errNativeContextExceeded
	}

	return fallback
}

func readNativeInferenceError(
	status int,
	reader io.Reader,
) error {

	raw, err := io.ReadAll(
		io.LimitReader(
			reader,
			maxNativeErrorBytes+1,
		),
	)

	if err != nil {
		return fmt.Errorf(
			"native inference HTTP %d", status,
		)
	}

	return classifyNativeInferenceError(
		status,
		raw,
	)
}
