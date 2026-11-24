package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

func (c *inferenceClient) eraseSlot(
	ctx context.Context,
) (int, error) {

	ctx, cancel := context.WithTimeout(
		ctx, 10*time.Second,
	)
	defer cancel()

	status, raw, err := c.request(
		ctx,
		http.MethodPost,
		"/slots/0?action=erase",
		nil,
	)

	if err != nil {
		return 0, err
	}

	if status != http.StatusOK {
		return 0, fmt.Errorf(
			"inference slot erase HTTP %d", status,
		)
	}

	var response struct {
		SlotID *int `json:"id_slot"`
		Erased *int `json:"n_erased"`
	}

	if err := json.Unmarshal(
		raw, &response,
	); err != nil {
		return 0, err
	}

	if response.SlotID == nil ||
		*response.SlotID != 0 ||
		response.Erased == nil ||
		*response.Erased < 0 {

		return 0, fmt.Errorf(
			"invalid inference slot erase response",
		)
	}

	return *response.Erased, nil
}

func (c *inferenceClient) clearRequestState(
	ctx context.Context,
) error {

	if _, err := c.eraseSlot(ctx); err != nil {
		return err
	}

	remaining, err := c.eraseSlot(ctx)

	if err != nil {
		return err
	}

	if remaining != 0 {
		return fmt.Errorf(
			"inference slot did not remain empty",
		)
	}

	return nil
}
