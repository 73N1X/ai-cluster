package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"errors"
	"time"
)

func dispatchDistributedInference(
	ctx context.Context,
	tx *sql.Tx,
	node *protocol.Node,
	credentialHash string,
) (*protocol.Job, bool, error) {

	if node == nil {
		return nil, false, nil
	}

	job, err := scanJob(tx.QueryRowContext(ctx, `
        SELECT j.id, j.type, j.status,
               j.worker_id, j.target_node_id,
               j.created_at, j.expires_at,
               j.runtime_id, j.catalog_sequence, j.model_id
        FROM jobs j
        JOIN nodes n ON n.id = ?
        WHERE n.credential_hash = ?
          AND n.revoked = 0
          AND j.type = 'distributed_inference'
          AND (
              j.worker_id = n.id
              OR j.target_node_id = n.id
          )
          AND j.status IN ('queued','dispatched','running')
          AND j.expires_at > ?
        LIMIT 1
    `,
		node.ID,
		credentialHash,
		time.Now().Unix(),
	))

	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}

	if err != nil {
		return nil, true, err
	}

	if !distributedInferenceEnabled() ||
		time.Until(job.ExpiresAt) < 2*time.Minute {

		return nil, true, nil
	}

	if err := loadJobGPUReservation(
		ctx, tx, job,
	); err != nil {
		return nil, true, err
	}

	session, err := loadDistributedInferenceSession(
		ctx, tx, job,
	)

	if err != nil {
		return nil, true, err
	}

	var participantState string
	var stopRequested int

	err = tx.QueryRowContext(ctx, `
        SELECT participant_state, stop_requested
        FROM distributed_inference_sessions
        WHERE job_id = ?
    `, job.ID).Scan(
		&participantState,
		&stopRequested,
	)

	if err != nil {
		return nil, true, err
	}

	if stopRequested != 0 {
		return nil, true, nil
	}

	distribution := masterRuntimeDistribution(
		job.RuntimeID,
	)

	participantDistribution := masterRuntimeDistribution(
		session.Plan.ParticipantRuntimeID,
	)

	if !protocol.DistributedRPCRuntimesCompatible(
		distribution, participantDistribution,
	) {
		return nil, true, nil
	}

	if node.ID == job.TargetNodeID {
		distribution = participantDistribution
	}

	if !protocol.RuntimeSupportsDistributedRPC(
		distribution,
	) ||
		!distributedInferenceNodeReady(
			node, distribution,
		) {

		return nil, true, nil
	}

	assignment := &protocol.DistributedInferenceAssignment{
		Token: session.Token,
		Plan:  session.Plan,
	}

	if node.ID == job.TargetNodeID {

		if participantState != "queued" &&
			participantState != "dispatched" {

			return nil, true, nil
		}

		device, err := selectDistributedInferenceDevice(
			node,
			distribution,
			session.Plan.Participant.GPUUUID,
			session.Plan.Participant.RequiredBytes,
		)

		if err != nil ||
			device.ResourceID !=
				session.Plan.Participant.ResourceID ||
			device.TotalBytes !=
				session.Plan.Participant.TotalBytes {

			return nil, true, nil
		}

		_, err = tx.ExecContext(ctx, `
            UPDATE distributed_inference_sessions
            SET participant_state = 'dispatched'
            WHERE job_id = ?
        `, job.ID)

		if err != nil {
			return nil, true, err
		}

		// Virtual participant job. Both roles share
		// the same persistent session identifier.
		job.Type = protocol.JobRPCParticipant
		job.RuntimeID = session.Plan.ParticipantRuntimeID
		job.WorkerID = node.ID
		job.TargetNodeID = session.Plan.Coordinator.NodeID

		assignment.Role =
			protocol.DistributedRoleParticipant

	} else {

		if participantState != "ready" ||
			(job.Status != protocol.JobQueued &&
				job.Status != protocol.JobDispatched) {

			return nil, true, nil
		}

		participant, err := loadJobNode(
			ctx, tx, session.Plan.Participant.NodeID,
		)

		if err != nil ||
			!distributedInferenceNodeReady(
				participant, participantDistribution,
			) {

			return nil, true, nil
		}

		device, err := selectDistributedInferenceDevice(
			node,
			distribution,
			session.Plan.Coordinator.GPUUUID,
			session.Plan.Coordinator.RequiredBytes,
		)

		if err != nil ||
			device.ResourceID !=
				session.Plan.Coordinator.ResourceID ||
			device.TotalBytes !=
				session.Plan.Coordinator.TotalBytes {

			return nil, true, nil
		}

		_, err = tx.ExecContext(ctx, `
            UPDATE jobs
            SET status = 'dispatched'
            WHERE id = ?
        `, job.ID)

		if err != nil {
			return nil, true, err
		}

		assignment.Role =
			protocol.DistributedRoleCoordinator

		job.Inference = session.Request
	}

	job.Distributed = assignment
	job.Status = protocol.JobDispatched

	return job, true, nil
}
