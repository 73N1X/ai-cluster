package ipc

import "context"

// ResponseObserver is an optional Handler extension.
//
// It is called after a successful authenticated response
// has been written to the transport.
//
// Successful writing does not guarantee that the client
// application has processed the response.
type ResponseObserver interface {
	AfterResponse(
		ctx context.Context,
		method string,
	)
}

func notifyResponseWritten(
	ctx context.Context,
	handler Handler,
	method string,
	response *Message,
) {
	if response == nil ||
		response.Error != nil ||
		len(response.Result) == 0 {

		return
	}

	observer, ok := handler.(ResponseObserver)

	if !ok {
		return
	}

	observer.AfterResponse(ctx, method)
}

// ResponseFailureObserver is notified when a successful
// handler response cannot be written to the transport.
type ResponseFailureObserver interface {
	AfterResponseFailure(
		ctx context.Context,
		method string,
	)
}

func notifyResponseFailed(
	ctx context.Context,
	handler Handler,
	method string,
	response *Message,
) {
	if response == nil ||
		response.Error != nil ||
		len(response.Result) == 0 {

		return
	}

	observer, ok := handler.(ResponseFailureObserver)

	if !ok {
		return
	}

	observer.AfterResponseFailure(ctx, method)
}
