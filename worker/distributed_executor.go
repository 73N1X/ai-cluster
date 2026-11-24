package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"log"
	"time"
)

func (n *NetworkManager) executeDistributedJob(
	ctx context.Context,
	master, token, nodeID, dataDir string,
	job protocol.Job,
) {

	if !validDistributedInferenceAssignment(
		job, nodeID,
	) {
		return
	}

	maintenanceGate.Lock()
	defer maintenanceGate.Unlock()

	ctx, cancel := context.WithDeadline(
		ctx,
		job.ExpiresAt.Add(-30*time.Second),
	)

	defer cancel()

	control := func(
		ctx context.Context,
		action string,
		message string,
		result *protocol.JobResult,
	) (
		protocol.DistributedInferenceControlResponse,
		error,
	) {

		return sendDistributedControl(
			ctx,
			master,
			token,
			protocol.DistributedInferenceControl{
				JobID:  job.ID,
				Action: action,
				Error:  message,
				Result: result,
			},
		)
	}

	reportFailure := func(err error) {

		message := err.Error()

		log.Printf(
			"Distributed execution failed: job=%s | %s",
			job.ID, message,
		)

		if len(message) > 512 {
			message = message[:512]
		}

		reportCtx, stop :=
			context.WithDeadline(
				context.Background(),
				job.ExpiresAt,
			)

		defer stop()

		_, reportErr := control(
			reportCtx,
			protocol.DistributedActionFailed,
			message,
			nil,
		)

		if reportErr != nil {
			log.Printf(
				"Distributed failure reporting unsuccessful: job=%s",
				job.ID,
			)
		}
	}

	if ctx.Err() != nil {
		reportFailure(ctx.Err())
		return
	}

	response, err := control(
		ctx,
		protocol.DistributedActionPoll,
		"",
		nil,
	)

	if err != nil {

		log.Printf(
			"Distributed initial control failed: job=%s | %v",
			job.ID, err,
		)

		return
	}

	if response.Stop {

		if job.Type == protocol.JobRPCParticipant {

			_, _ = control(
				ctx,
				protocol.DistributedActionStopped,
				"",
				nil,
			)
		}

		return
	}

	if job.Type == protocol.JobRPCParticipant {

		err := n.executeRPCParticipant(
			ctx,
			master,
			token,
			dataDir,
			job,
		)

		if err != nil {
			reportFailure(err)
		}

		return
	}

	response, err = control(
		ctx,
		protocol.DistributedActionRunning,
		"",
		nil,
	)

	if err != nil {
		reportFailure(err)
		return
	}

	if response.Stop {
		return
	}

	executionCtx, executionCancel :=
		context.WithCancel(ctx)

	monitorDone := make(chan struct{})

	go func() {

		defer close(monitorDone)

		ticker := time.NewTicker(
			2 * time.Second,
		)

		defer ticker.Stop()

		for {

			select {

			case <-executionCtx.Done():
				return

			case <-ticker.C:

				response, err := control(
					executionCtx,
					protocol.DistributedActionPoll,
					"",
					nil,
				)

				if err != nil || response.Stop {
					executionCancel()
					return
				}
			}
		}
	}()

	output, err :=
		n.executeDistributedCoordinator(
			executionCtx,
			dataDir,
			job,
		)

	executionCancel()

	<-monitorDone

	if err != nil {
		reportFailure(err)
		return
	}

	if ctx.Err() != nil {
		reportFailure(ctx.Err())
		return
	}

	result := protocol.JobResult{
		JobID:     job.ID,
		Status:    protocol.JobCompleted,
		Inference: &output,
	}

	response, err = control(
		ctx,
		protocol.DistributedActionFinish,
		"",
		&result,
	)

	if err != nil {

		reportFailure(
			fmt.Errorf(
				"distributed result submission failed",
			),
		)

		return
	}

	log.Printf(
		"Distributed coordinator finished: job=%s | stop=%t",
		job.ID,
		response.Stop,
	)
}
