package main

import (
	"ai-cluster/protocol"
	"context"
	"errors"
	"fmt"
	"time"
)

var errElasticMasterStop = errors.New("elastic Master requested stop")

var errElasticControlLost = errors.New("elastic control communication lost")

var errElasticLocalCleanupUnconfirmed = errors.New("elastic local cleanup unconfirmed")

type elasticControlledExecutionHooks struct {
	recordClean func() error

	control elasticControlTransport

	coordinator func(
		context.Context,
		func(context.Context) error,
	) (protocol.InferenceResult, bool, error)

	participant func(
		context.Context,
		func(context.Context) error,
	) (bool, error)
}

type elasticControlledExecutionOutcome struct {

	// LocalClean reflects executor-reported cleanup.
	// It is not independent proof of OS-level process
	// termination. R5.6 will strengthen this guarantee.
	LocalClean bool

	// StoppedAcknowledged records a successful Master
	// response, not merely an attempted HTTP request.
	StoppedAcknowledged bool

	ResultAccepted bool

	Finalized bool
}

// Internal lifecycle primitive.
//
// The caller MUST already own exclusive Worker admission,
// maintenance access and a fresh execution claim.
//
// This function must never be used to acknowledge an
// unknown or recovered execution from a previous process.
//
// A false LocalClean requires quarantine.
// A missing acknowledgement requires persistent recovery.
//
// Not connected to the active job dispatcher.
func runElasticControlledExecution(
	parent context.Context,
	job *protocol.Job,
	hooks elasticControlledExecutionHooks,
	pollInterval time.Duration,
) (
	outcome elasticControlledExecutionOutcome,
	err error,
) {

	if parent == nil ||
		job == nil ||
		job.Elastic == nil ||
		hooks.control == nil ||
		pollInterval <= 0 ||
		!protocol.ValidDistributedInferenceToken(job.ID) ||
		!protocol.ValidDistributedInferenceToken(
			job.Elastic.PlanSHA256,
		) ||
		job.Status != protocol.JobDispatched {

		return outcome, fmt.Errorf(
			"invalid elastic controlled execution",
		)
	}

	coordinator := job.Type ==
		protocol.JobElasticInference

	participant := job.Type ==
		protocol.JobElasticRPCParticipant

	if (coordinator &&
		(job.Elastic.Role != protocol.ElasticComputeRoleCoordinator ||
			hooks.coordinator == nil)) ||
		(participant &&
			(job.Elastic.Role != protocol.ElasticComputeRoleParticipant ||
				hooks.participant == nil)) ||
		(!coordinator && !participant) {

		return outcome, fmt.Errorf(
			"invalid elastic execution role",
		)
	}

	deadlineCtx, deadlineCancel :=
		context.WithDeadline(
			parent,
			job.ExpiresAt.Add(-30*time.Second),
		)

	defer deadlineCancel()

	executionCtx, executionCancel :=
		context.WithCancelCause(deadlineCtx)

	defer executionCancel(nil)

	// The request identity is derived from the
	// authenticated assignment, never from telemetry.
	control := func(
		ctx context.Context,
		action string,
		result *protocol.JobResult,
	) (protocol.ElasticControlResponse, error) {

		request := protocol.ElasticControlRequest{
			Version:    protocol.ElasticComputeProtocolVersion,
			JobID:      job.ID,
			PlanSHA256: job.Elastic.PlanSHA256,
			Action:     action,
			Result:     result,
		}

		if err := protocol.ValidateElasticControlRequest(
			&request,
		); err != nil {

			return protocol.ElasticControlResponse{}, err
		}

		response, err := hooks.control(
			ctx,
			request,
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

	// Use an independent bounded context for reporting.
	// Execution cancellation must not prevent cleanup ACKs.
	var cleanPersistenceAttempted bool
	var cleanPersistenceErr error

	persistLocalClean := func() error {

		if !outcome.LocalClean || hooks.recordClean == nil {
			return nil
		}

		if !cleanPersistenceAttempted {

			cleanPersistenceAttempted = true

			cleanPersistenceErr = hooks.recordClean()
		}

		return cleanPersistenceErr
	}

	report := func(
		action string,
		result *protocol.JobResult,
	) (protocol.ElasticControlResponse, error) {

		// Failure notification does not require cleanup.
		// Successful output and stopped do.
		if action != protocol.ElasticControlFailed {

			if persistErr := persistLocalClean(); persistErr != nil {

				return protocol.ElasticControlResponse{}, persistErr
			}
		}

		ctx, cancel := context.WithTimeout(
			context.Background(),
			15*time.Second,
		)

		defer cancel()

		return control(ctx, action, result)
	}

	acknowledgeStopped := func() error {

		if !outcome.LocalClean {

			return errElasticLocalCleanupUnconfirmed
		}

		response, err := report(
			protocol.ElasticControlStopped,
			nil,
		)

		if err != nil {
			return err
		}

		if !response.Stop {

			return fmt.Errorf(
				"Master did not acknowledge elastic stop",
			)
		}

		outcome.StoppedAcknowledged = true
		outcome.Finalized = response.Finalized

		return nil
	}

	reportFailure := func(cause error) error {

		response, reportErr := report(
			protocol.ElasticControlFailed,
			nil,
		)

		if reportErr != nil {

			return errors.Join(
				cause,
				reportErr,
			)
		}

		if !response.Stop {

			return errors.Join(
				cause,
				fmt.Errorf("Master did not accept elastic failure"),
			)
		}

		if !outcome.LocalClean {

			// Failure is not cleanup.
			// Never emit stopped for an uncertain executor.
			return errors.Join(
				cause,
				errElasticLocalCleanupUnconfirmed,
			)
		}

		if response.Finalized {

			outcome.Finalized = true

			return cause
		}

		return errors.Join(
			cause,
			acknowledgeStopped(),
		)
	}

	// Under the mandatory fresh-claim precondition,
	// no process belonging to this assignment has started.

	outcome.LocalClean = true

	// Also persist evidence for a fresh claim which
	// exits before any executor is launched.
	defer func() {

		if outcome.LocalClean {

			if persistErr := persistLocalClean(); persistErr != nil {

				err = errors.Join(err, persistErr)
			}
		}
	}()

	initial, err := control(
		executionCtx,
		protocol.ElasticControlPoll,
		nil,
	)

	if err != nil {

		// No launch on uncertain Master state.
		// Persistent recovery is responsible for this job.
		return outcome, errors.Join(
			errElasticControlLost,
			err,
		)
	}

	if initial.Stop {

		if initial.Finalized {

			outcome.Finalized = true

			return outcome, nil
		}

		return outcome, acknowledgeStopped()
	}

	if err := executionCtx.Err(); err != nil {

		return outcome, reportFailure(err)
	}

	monitorCtx, monitorCancel :=
		context.WithCancel(executionCtx)

	monitorDone := make(chan struct{})

	go func() {

		defer close(monitorDone)

		ticker := time.NewTicker(pollInterval)

		defer ticker.Stop()

		for {

			select {

			case <-monitorCtx.Done():

				return

			case <-ticker.C:

				response, err := control(
					monitorCtx,
					protocol.ElasticControlPoll,
					nil,
				)

				// A normal monitor shutdown must not be
				// converted into a communication failure.
				if monitorCtx.Err() != nil {
					return
				}

				if err != nil {

					executionCancel(
						errors.Join(
							errElasticControlLost,
							err,
						),
					)

					return
				}

				if response.Stop {

					executionCancel(
						errElasticMasterStop,
					)

					return
				}
			}
		}
	}()

	stopMonitor := func() {

		monitorCancel()

		<-monitorDone
	}

	defer stopMonitor()

	// Executor callbacks must be synchronous and called
	// before returning from the execution hook.
	transitionConfirmed := false

	transition := func(
		ctx context.Context,
		action string,
	) error {

		if err := ctx.Err(); err != nil {
			return err
		}

		response, err := control(
			ctx,
			action,
			nil,
		)

		if err != nil {

			executionCancel(
				errors.Join(
					errElasticControlLost,
					err,
				),
			)

			return err
		}

		if response.Stop {

			executionCancel(
				errElasticMasterStop,
			)

			return errElasticMasterStop
		}

		transitionConfirmed = true

		return nil
	}

	var output protocol.InferenceResult
	var executionErr error

	// Until the executor explicitly reports otherwise,
	// assume that launched resources may still be active.
	outcome.LocalClean = false

	if coordinator {

		output,
			outcome.LocalClean,
			executionErr =
			hooks.coordinator(
				executionCtx,
				func(ctx context.Context) error {

					return transition(
						ctx,
						protocol.ElasticControlRunning,
					)
				},
			)

	} else {

		outcome.LocalClean,
			executionErr =
			hooks.participant(
				executionCtx,
				func(ctx context.Context) error {

					return transition(
						ctx,
						protocol.ElasticControlReady,
					)
				},
			)
	}

	stopMonitor()

	cause := context.Cause(executionCtx)

	if !outcome.LocalClean {

		return outcome, reportFailure(
			errors.Join(
				executionErr,
				cause,
				errElasticLocalCleanupUnconfirmed,
			),
		)
	}

	// An explicit Master stop is normal for a participant.
	// Independent execution errors still report failure.
	if errors.Is(cause, errElasticMasterStop) {

		if executionErr == nil ||
			errors.Is(
				executionErr,
				errElasticMasterStop,
			) ||
			errors.Is(
				executionErr,
				context.Canceled,
			) {

			return outcome, acknowledgeStopped()
		}
	}

	if executionErr != nil || cause != nil {

		return outcome, reportFailure(
			errors.Join(executionErr, cause),
		)
	}

	if !transitionConfirmed {

		return outcome, reportFailure(
			fmt.Errorf(
				"elastic execution transition not confirmed",
			),
		)
	}

	if participant {

		// A participant must remain active until an
		// authorized stop or an execution failure.
		return outcome, reportFailure(
			fmt.Errorf(
				"elastic participant exited without stop",
			),
		)
	}

	result := &protocol.JobResult{
		JobID:     job.ID,
		Status:    protocol.JobCompleted,
		Inference: &output,
	}

	response, err := report(
		protocol.ElasticControlFinish,
		result,
	)

	if err != nil {

		// A lost finish response does NOT prove that the
		// Master failed to persist the successful result.
		//
		// Never overwrite a potentially accepted result
		// with a failure report. Journal-based recovery
		// must retry the identical finish payload.
		return outcome, errors.Join(
			errElasticControlLost,
			err,
		)
	}

	outcome.ResultAccepted = response.ResultAccepted
	outcome.Finalized = response.Finalized

	if !response.Stop {

		return outcome, fmt.Errorf(
			"elastic finish did not enter stopping state",
		)
	}

	if response.Finalized {

		return outcome, nil
	}

	return outcome, acknowledgeStopped()
}

// Concrete executor adapter.
//
// Requires a fresh durable execution claim and an
// exclusive Worker-wide admission/maintenance lease.
//
// Do not register this adapter until R5.6 has established
// persistent recovery and OS-level cleanup guarantees.
func (n *NetworkManager) executeControlledElasticAssignment(
	parent context.Context,
	dataDir string,
	nodeID string,
	job *protocol.Job,
	limits protocol.ElasticComputeLimits,
	policy *protocol.ElasticRuntimePolicy,
	transport elasticControlTransport,
	recordClean func() error,
) (elasticControlledExecutionOutcome, error) {

	var empty elasticControlledExecutionOutcome

	if n == nil ||
		parent == nil ||
		policy == nil ||
		transport == nil ||
		recordClean == nil {

		return empty, fmt.Errorf(
			"elastic execution configuration missing",
		)
	}

	if err := validateElasticCUDAJobAssignment(
		job,
		nodeID,
		limits,
		time.Now(),
	); err != nil {

		return empty, err
	}

	hooks := elasticControlledExecutionHooks{

		recordClean: recordClean,

		control: transport,

		coordinator: func(
			ctx context.Context,
			onRunning func(context.Context) error,
		) (protocol.InferenceResult, bool, error) {

			return n.executeElasticCoordinator(
				ctx,
				dataDir,
				job,
				nodeID,
				limits,
				newElasticPinnedRuntimeVerifier(policy),
				onRunning,
			)
		},

		participant: func(
			ctx context.Context,
			onReady func(context.Context) error,
		) (bool, error) {

			return n.executeElasticRPCParticipant(
				ctx,
				dataDir,
				job,
				nodeID,
				limits,
				policy,
				onReady,
			)
		},
	}

	return runElasticControlledExecution(
		parent,
		job,
		hooks,
		2*time.Second,
	)
}
