package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"log"
	"time"
)

func (n *NetworkManager) executeRPCParticipant(
	ctx context.Context,
	master string,
	token string,
	dataDir string,
	job protocol.Job,
) error {

	if !validDistributedInferenceAssignment(
		job, job.WorkerID,
	) ||
		job.Type != protocol.JobRPCParticipant {

		return fmt.Errorf(
			"invalid RPC participant assignment",
		)
	}

	if err := drainInferenceManagers(); err != nil {
		return err
	}

	assignment := job.Distributed

	process, port, err :=
		startRPCParticipantProcess(
			ctx,
			dataDir,
			job.RuntimeID,
			assignment.Plan.Participant.GPUUUID,
		)

	if err != nil {
		return err
	}

	defer func() {
		process.Stop()
		_, _ = process.Wait()
	}()

	if err := waitRPCProcessReady(
		ctx, process, port,
	); err != nil {

		return err
	}

	proxy, err := n.startRPCParticipantProxy(
		ctx,
		assignment.Plan.Coordinator.NodeID,
		assignment.Token,
		port,
	)

	if err != nil {
		return err
	}

	defer proxy.Close()

	control := func(action string) (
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
			},
		)
	}

	response, err := control(
		protocol.DistributedActionReady,
	)

	if err != nil {
		return err
	}

	log.Printf(
		"Distributed RPC participant ready: job=%s | pid=%d",
		job.ID,
		process.PID,
	)

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for !response.Stop {

		select {

		case <-ctx.Done():
			return ctx.Err()

		case <-process.Done():
			return fmt.Errorf(
				"RPC participant process exited",
			)

		case <-proxy.done:
			return fmt.Errorf(
				"RPC participant proxy exited",
			)

		case <-ticker.C:

			response, err = control(
				protocol.DistributedActionPoll,
			)

			if err != nil {
				return err
			}
		}
	}

	proxy.Close()

	process.Stop()

	if _, err := process.Wait(); err != nil {
		return fmt.Errorf(
			"RPC participant cleanup failed: %w",
			err,
		)
	}

	_, err = control(
		protocol.DistributedActionStopped,
	)

	if err != nil {
		return err
	}

	log.Printf(
		"Distributed RPC participant released: job=%s",
		job.ID,
	)

	return nil
}
