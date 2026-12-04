package main

import (
	"ai-cluster/protocol"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var elasticRecoveryGate sync.Mutex

func (j *elasticExecutionJournal) recoveryRequest(
	action string,
) protocol.ElasticControlRequest {
	return protocol.ElasticControlRequest{
		Version:    protocol.ElasticComputeProtocolVersion,
		JobID:      j.claim.JobID,
		PlanSHA256: j.claim.PlanSHA256,
		Action:     action,
	}
}

// Recovery never starts an executor.
//
// Only persisted cleanup evidence permits replay of a
// successful result or a stopped acknowledgement.
func reconcileRecoveredElasticJournal(
	ctx context.Context,
	j *elasticExecutionJournal,
	nodeID string,
	transport elasticControlTransport,
) error {
	if ctx == nil || j == nil || transport == nil ||
		j.claim.WorkerID != nodeID {
		return errElasticJournalConflict
	}

	resolved, err := j.resolved()
	if err != nil {
		return err
	}
	if resolved {
		return nil
	}

	clean, err := j.hasLocalClean()
	if err != nil {
		return err
	}
	if !clean {
		return errElasticLocalCleanupUnconfirmed
	}

	send := j.wrapTransport(transport)

	request := func(
		req protocol.ElasticControlRequest,
	) (protocol.ElasticControlResponse, error) {
		var empty protocol.ElasticControlResponse

		if err := ctx.Err(); err != nil {
			return empty, err
		}

		requestCtx, cancel := context.WithTimeout(
			ctx, 15*time.Second,
		)
		defer cancel()

		response, err := send(requestCtx, req)
		if err != nil {
			return empty, err
		}

		if err := validateElasticControlResponse(
			req, response,
		); err != nil {
			return empty, err
		}

		return response, nil
	}

	requireStop := func(req protocol.ElasticControlRequest) error {
		response, err := request(req)
		if err != nil {
			return err
		}
		if !response.Stop {
			return errElasticJournalConflict
		}
		return nil
	}

	stopped, err := j.readIntent(protocol.ElasticControlStopped)
	if err != nil {
		return err
	}

	if stopped != nil {
		return requireStop(*stopped)
	}

	finish, err := j.readIntent(protocol.ElasticControlFinish)
	if err != nil {
		return err
	}

	failed, err := j.readIntent(protocol.ElasticControlFailed)
	if err != nil {
		return err
	}

	switch {
	case finish != nil:

		// Retry the identical successful result.
		// Expiration does not invalidate cleanup delivery.
		if err := requireStop(*finish); err != nil {
			return err
		}

	case failed != nil:

		if err := requireStop(*failed); err != nil {
			return err
		}

	default:

		response, err := request(
			j.recoveryRequest(protocol.ElasticControlPoll),
		)
		if err != nil {
			return err
		}

		// The process is clean but no result was persisted.
		// Never manufacture a successful inference.
		if !response.Stop {
			if err := requireStop(
				j.recoveryRequest(protocol.ElasticControlFailed),
			); err != nil {
				return err
			}
		}
	}

	return requireStop(
		j.recoveryRequest(protocol.ElasticControlStopped),
	)
}

func recoverElasticNamespace(
	ctx context.Context,
	dataDir, master, nodeID string,
	transport elasticControlTransport,
) error {
	if ctx == nil || dataDir == "" || master == "" ||
		transport == nil ||
		!protocol.ValidDistributedInferenceNodeID(nodeID) {
		return errElasticJournalConflict
	}

	root := filepath.Join(
		jobStorageDir(dataDir, master, nodeID),
		"elastic-v2",
	)

	for _, dir := range []string{
		filepath.Join(dataDir, "jobs"),
		filepath.Dir(root),
		root,
	} {
		if err := elasticJournalDirectory(dir); err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
	}

	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}

	var combined error

	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return errors.Join(combined, err)
		}

		journal, err := loadRecoveredElasticJournal(
			filepath.Join(root, entry.Name()),
		)

		if err == nil {
			err = reconcileRecoveredElasticJournal(
				ctx, journal, nodeID, transport,
			)
		}

		combined = errors.Join(combined, err)
	}

	return combined
}

// Apply quarantine before any new remote job is admitted.
func serviceElasticRecovery(
	ctx context.Context,
	dataDir, master, nodeID string,
	transport elasticControlTransport,
) error {
	if ctx == nil || ctx.Err() != nil ||
		transport == nil {
		return errElasticJournalConflict
	}

	if !elasticRecoveryGate.TryLock() {
		return errElasticExecutionAlreadyClaimed
	}
	defer elasticRecoveryGate.Unlock()

	if err := refreshElasticQuarantine(
		dataDir, workerAvailability,
	); err == nil {
		return nil
	}

	if _, ok := workerAvailability.BlockAndCancel(
		availabilityElasticQuarantine,
	); !ok {
		return errElasticJournalConflict
	}

	recoveryCtx, cancel := context.WithTimeout(
		ctx, 30*time.Second,
	)
	defer cancel()

	release, err := acquireMaintenanceContext(
		recoveryCtx, &maintenanceGate, false,
	)
	if err != nil {
		return err
	}
	defer release()

	recoveryErr := recoverElasticNamespace(
		recoveryCtx, dataDir, master, nodeID, transport,
	)

	return errors.Join(
		recoveryErr,
		refreshElasticQuarantine(
			dataDir, workerAvailability,
		),
	)
}

// Internal dispatcher adapter.
//
// Runtime policy must be explicitly supplied by the
// activation layer. No automatic approval is permitted.
func (n *NetworkManager) executeGuardedElasticAssignment(
	parent context.Context,
	dataDir, master, nodeID string,
	job *protocol.Job,
	limits protocol.ElasticComputeLimits,
	policy *protocol.ElasticRuntimePolicy,
	transport elasticControlTransport,
) (
	outcome elasticControlledExecutionOutcome,
	err error,
) {
	if n == nil || parent == nil || parent.Err() != nil ||
		policy == nil || transport == nil ||
		job == nil || dataDir == "" || master == "" {
		return outcome, errElasticJournalConflict
	}

	if err := validateElasticCUDAJobAssignment(
		job, nodeID, limits, time.Now(),
	); err != nil {
		return outcome, err
	}

	if !elasticRecoveryGate.TryLock() {
		return outcome, errElasticExecutionAlreadyClaimed
	}
	defer elasticRecoveryGate.Unlock()

	if err := refreshElasticQuarantine(
		dataDir, workerAvailability,
	); err != nil {
		return outcome, err
	}

	if job.GPUResourceID != "" ||
		!activeRemoteReservations.Acquire(*job) {
		return outcome, errElasticJournalConflict
	}
	defer activeRemoteReservations.Release(job.ID)

	ctx, releaseAdmission, admitted :=
		workerAvailability.BeginContext(parent)

	if !admitted {
		return outcome, errElasticJournalConflict
	}
	defer releaseAdmission()

	releaseMaintenance, err := acquireMaintenanceContext(
		ctx, &maintenanceGate, false,
	)
	if err != nil {
		return outcome, err
	}
	defer releaseMaintenance()

	if err := refreshElasticQuarantine(
		dataDir, workerAvailability,
	); err != nil {
		return outcome, err
	}

	if err := ctx.Err(); err != nil {
		return outcome, err
	}

	// Quarantine must be established BEFORE ownership
	// of the Worker and maintenance gate is released.
	defer func() {
		quarantineErr := refreshElasticQuarantine(
			dataDir, workerAvailability,
		)

		if quarantineErr != nil {
			_, _ = workerAvailability.BlockAndCancel(
				availabilityElasticQuarantine,
			)
		}

		err = errors.Join(err, quarantineErr)
	}()

	return n.executeJournaledElasticAssignment(
		ctx,
		dataDir,
		master,
		nodeID,
		job,
		limits,
		policy,
		transport,
	)
}
