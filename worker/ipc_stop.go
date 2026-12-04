package main

import (
	"ai-cluster/ipc"
	"context"
	"encoding/json"
	"log"
	"sync"
)

type workerStopController struct {
	mu sync.Mutex

	availability *availabilityController
	stop         context.CancelFunc
	persistStop  func() error

	requested  bool
	finishOnce sync.Once
}

func (s *workerStopController) request() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.requested {
		return true
	}

	if s.availability == nil || s.stop == nil {
		return false
	}

	if s.persistStop != nil {
		if err := s.persistStop(); err != nil {

			log.Printf(
				"Could not persist local Worker stop: %v",
				err,
			)

			return false
		}
	}

	if !s.availability.SetBlock(
		availabilityShutdown,
		true,
	) {
		return false
	}

	s.requested = true

	return true
}

func (s *workerStopController) finish() {
	s.mu.Lock()
	requested := s.requested
	s.mu.Unlock()

	if !requested {
		return
	}

	s.finishOnce.Do(func() {
		count, _ := s.availability.BlockAndCancel(
			availabilityShutdown,
		)

		log.Printf(
			"Local Worker stop requested: executions=%d",
			count,
		)

		s.stop()
	})
}

func (h *ipcWorkerHandler) handleStopRequest(
	ctx context.Context,
	params json.RawMessage,
) (any, *ipc.Error) {

	if ctx.Err() != nil {
		return nil, &ipc.Error{
			Code:    ipc.ErrCodeConnectionClosed,
			Message: "Worker stopping",
		}
	}

	if !emptyManagementParams(params) {
		return nil, &ipc.Error{
			Code:    ipc.ErrCodeInvalidParams,
			Message: "Expected empty stop parameters",
		}
	}

	controller := h.stopController

	if controller == nil ||
		controller.availability == nil ||
		controller.stop == nil {

		return nil, &ipc.Error{
			Code:    ipc.ErrCodeInternal,
			Message: "Worker lifecycle unavailable",
		}
	}

	if controller.availability != h.availabilityController() {
		return nil, &ipc.Error{
			Code:    ipc.ErrCodeInternal,
			Message: "Worker lifecycle controller mismatch",
		}
	}

	accepted := controller.request()

	return ipc.ManagementResult{
		Accepted: accepted,
		Availability: desktopAvailabilityStatus(
			controller.availability,
		),
	}, nil
}

func (h *ipcWorkerHandler) AfterResponse(
	ctx context.Context,
	method string,
) {
	if method == ipc.MethodStopWorker &&
		h.stopController != nil {

		h.stopController.finish()
	}
}

func (h *ipcWorkerHandler) AfterResponseFailure(
	ctx context.Context,
	method string,
) {
	if method == ipc.MethodStopWorker &&
		h.stopController != nil {

		h.stopController.finish()
	}
}

var _ ipc.ResponseObserver = (*ipcWorkerHandler)(nil)
var _ ipc.ResponseFailureObserver = (*ipcWorkerHandler)(nil)
