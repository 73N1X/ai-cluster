package main

import (
	"ai-cluster/ipc"
	"bytes"
	"context"
	"encoding/json"
	"io"
)

func desktopAvailabilityStatus(
	c *availabilityController,
) ipc.AvailabilityStatus {

	snapshot := c.Snapshot()

	result := ipc.AvailabilityStatus{
		Accepting:    snapshot.Accepting,
		State:        snapshot.State,
		Active:       snapshot.Active,
		ChangedAt:    snapshot.ChangedAt,
		DrainPending: snapshot.DrainPending,
		DrainError:   snapshot.DrainError,

		Blocks: make(
			[]ipc.AvailabilityBlock,
			0,
			len(snapshot.Blocks),
		),
	}

	if !snapshot.DrainCompletedAt.IsZero() {
		completed := snapshot.DrainCompletedAt
		result.DrainCompletedAt = &completed
	}

	for _, block := range snapshot.Blocks {
		result.Blocks = append(
			result.Blocks,
			ipc.AvailabilityBlock{
				Reason: string(block.Reason),
				Since:  block.Since,
			},
		)
	}

	return result
}

func emptyManagementParams(raw json.RawMessage) bool {

	raw = bytes.TrimSpace(raw)

	if len(raw) == 0 ||
		bytes.Equal(raw, []byte("null")) {

		return true
	}

	var object map[string]json.RawMessage

	if err := json.Unmarshal(raw, &object); err != nil {
		return false
	}

	return object != nil && len(object) == 0
}

func decodeGamingModeRequest(
	raw json.RawMessage,
) (bool, bool) {

	// Require an explicit boolean.
	// Reject unknown and duplicate fields.

	decoder := json.NewDecoder(bytes.NewReader(raw))

	opening, err := decoder.Token()

	if err != nil || opening != json.Delim('{') {
		return false, false
	}

	if !decoder.More() {
		return false, false
	}

	key, err := decoder.Token()

	if err != nil || key != "enabled" {
		return false, false
	}

	var enabled *bool

	if err := decoder.Decode(&enabled); err != nil ||
		enabled == nil {

		return false, false
	}

	if decoder.More() {
		return false, false
	}

	closing, err := decoder.Token()

	if err != nil || closing != json.Delim('}') {
		return false, false
	}

	if _, err := decoder.Token(); err != io.EOF {
		return false, false
	}

	return *enabled, true
}

func handleDesktopManagement(
	ctx context.Context,
	c *availabilityController,
	method string,
	params json.RawMessage,
) (any, *ipc.Error) {

	if ctx.Err() != nil {
		return nil, &ipc.Error{
			Code:    ipc.ErrCodeConnectionClosed,
			Message: "Worker stopping",
		}
	}

	if !ipc.IsManagementMethod(method) {
		return nil, &ipc.Error{
			Code:    ipc.ErrCodeMethodNotFound,
			Message: "Unknown management method",
		}
	}

	invalidParams := func() (any, *ipc.Error) {
		return nil, &ipc.Error{
			Code:    ipc.ErrCodeInvalidParams,
			Message: "Invalid management parameters",
		}
	}

	var gamingEnabled bool

	if method == ipc.MethodSetGamingMode {

		enabled, valid := decodeGamingModeRequest(
			params,
		)

		if !valid {
			return invalidParams()
		}

		gamingEnabled = enabled

	} else if !emptyManagementParams(params) {

		return invalidParams()
	}

	accepted := false
	cancelled := 0

	switch method {

	case ipc.MethodGetAvailability:

		return desktopAvailabilityStatus(c), nil

	case ipc.MethodPauseWorker:

		accepted = c.SetBlock(
			availabilityManualPause,
			true,
		)

	case ipc.MethodResumeWorker:

		accepted = c.SetBlock(
			availabilityManualPause,
			false,
		)

	case ipc.MethodSetGamingMode:

		if gamingEnabled {

			cancelled, accepted = c.BlockAndCancel(
				availabilityManualGaming,
			)

		} else {

			accepted = c.SetBlock(
				availabilityManualGaming,
				false,
			)
		}

	case ipc.MethodCancelActiveJobs:

		cancelled, accepted = c.BlockAndCancel(
			availabilityManualPause,
		)
	}

	return ipc.ManagementResult{
		Accepted:            accepted,
		CancelledExecutions: cancelled,
		Availability:        desktopAvailabilityStatus(c),
	}, nil
}
