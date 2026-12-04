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
	releaseAdmission func(),
) {

	if !validDistributedInferenceAssignment(
		job, nodeID,
	) {
		return
	}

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

	releaseMaintenance := func() {}

	releaseResources := func() {
		releaseMaintenance()
		releaseAdmission()
	}

	reportFailure := func(err error) {

		releaseResources()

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

	var gateErr error

	releaseMaintenance, gateErr = acquireMaintenanceContext(
		ctx,
		&maintenanceGate,
		false,
	)

	if gateErr != nil {
		releaseMaintenance = func() {}

		reportFailure(gateErr)
		return
	}

	defer releaseResources()

	if ctx.Err() != nil {
		releaseMaintenance()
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
		} else {
			reportFailure(fmt.Errorf("distributed execution cancelled"))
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
		reportFailure(
			fmt.Errorf("distributed execution cancelled"),
		)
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

	releaseResources()

	if err != nil {
		reportFailure(err)
		return
	}

	result := protocol.JobResult{
		JobID:     job.ID,
		Status:    protocol.JobCompleted,
		Inference: &output,
	}

	resultCtx, cancelResult := context.WithDeadline(
		context.Background(),
		job.ExpiresAt,
	)

	defer cancelResult()

	response, err = control(
		resultCtx,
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
