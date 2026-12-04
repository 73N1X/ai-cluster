package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"time"
)

// The execution lifecycle depends on this interface,
// not on HTTP, WebSocket or a serialization format.
//
// Future Inferion Bus Protocol transports may implement
// the same contract using binary Protobuf messages.
type elasticControlTransport func(
	context.Context,
	protocol.ElasticControlRequest,
) (protocol.ElasticControlResponse, error)

func validateElasticControlResponse(
	request protocol.ElasticControlRequest,
	response protocol.ElasticControlResponse,
) error {

	if response.Version != protocol.ElasticComputeProtocolVersion ||
		response.Status != "ok" ||
		(response.Finalized && !response.Stop) ||
		(response.ResultAccepted &&
			(request.Action != protocol.ElasticControlFinish ||
				!response.Stop)) {

		return fmt.Errorf(
			"invalid elastic control response",
		)
	}

	return nil
}

// Temporary HTTP adapter.
//
// IBP will replace this transport without changing the
// execution lifecycle or its transaction semantics.
func newElasticHTTPControlTransport(
	master string,
	token string,
) elasticControlTransport {

	return func(
		ctx context.Context,
		request protocol.ElasticControlRequest,
	) (protocol.ElasticControlResponse, error) {

		var response protocol.ElasticControlResponse

		if ctx == nil ||
			master == "" ||
			token == "" {

			return response, fmt.Errorf(
				"missing elastic control transport configuration",
			)
		}

		if err := protocol.ValidateElasticControlRequest(
			&request,
		); err != nil {

			return response, err
		}

		requestCtx, cancel := context.WithTimeout(
			ctx,
			10*time.Second,
		)

		defer cancel()

		_, err := post(
			requestCtx,
			master,
			token,
			"/api/v1/nodes/jobs/elastic-control",
			request,
			200,
			&response,
		)

		if err != nil {

			return protocol.ElasticControlResponse{}, err
		}

		if err := validateElasticControlResponse(
			request,
			response,
		); err != nil {

			return protocol.ElasticControlResponse{}, err
		}

		return response, nil
	}
}
