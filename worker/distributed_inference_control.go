package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"time"
)

func sendDistributedControl(
	ctx context.Context,
	master string,
	token string,
	request protocol.DistributedInferenceControl,
) (protocol.DistributedInferenceControlResponse, error) {

	var response protocol.DistributedInferenceControlResponse

	requestCtx, cancel := context.WithTimeout(
		ctx, 10*time.Second,
	)

	defer cancel()

	_, err := post(
		requestCtx,
		master,
		token,
		"/api/v1/nodes/jobs/distributed-control",
		request,
		200,
		&response,
	)

	if err != nil {
		return response, err
	}

	if response.Status != "ok" {
		return response, fmt.Errorf(
			"distributed control rejected",
		)
	}

	return response, nil
}
