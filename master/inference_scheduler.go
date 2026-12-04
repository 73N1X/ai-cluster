package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"errors"
	"os"
	"time"
)

var errNoInferenceCandidate = errors.New(
	"no eligible inference candidate",
)

func automaticInferenceEnabled() bool {
	return inferenceJobsEnabled() &&
		os.Getenv("CLUSTER_AUTO_INFERENCE") == "1"
}

func selectAutomaticInference(
	ctx context.Context,
	tx *sql.Tx,
	modelID string,
	sequence uint64,
	request *protocol.InferenceRequest,
) (inferenceCandidate, error) {

	var empty inferenceCandidate

	if !automaticInferenceEnabled() ||
		request == nil ||
		request.BenchmarkProfile != "" ||
		request.Backend != "" ||
		request.RuntimeID != "" ||
		request.GPUUUID != "" {

		return empty, errNoInferenceCandidate
	}

	model := masterModelDistribution(modelID)

	if model == nil ||
		masterModelCatalog == nil ||
		masterModelCatalog.Sequence != sequence {

		return empty, errNoInferenceCandidate
	}

	now := time.Now().UTC()

	rows, err := tx.QueryContext(ctx, `
        SELECT n.id
        FROM nodes n

        WHERE n.revoked = 0
        AND n.last_seen >= ?

        ORDER BY n.id
    `, now.Add(-NodeTimeout).Unix())

	if err != nil {
		return empty, err
	}

	workerIDs := make([]string, 0)

	for rows.Next() {

		var workerID string

		if err := rows.Scan(&workerID); err != nil {
			rows.Close()
			return empty, err
		}

		workerIDs = append(workerIDs, workerID)
	}

	err = rows.Err()
	rows.Close()

	if err != nil {
		return empty, err
	}

	candidates := make([]inferenceCandidate, 0)

	for _, workerID := range workerIDs {

		if err := ctx.Err(); err != nil {
			return empty, err
		}

		node, err := loadJobNode(
			ctx, tx, workerID,
		)

		if err == sql.ErrNoRows {
			continue
		}

		if err != nil {
			return empty, err
		}

		discovered := discoverInferenceCandidates(
			node,
			model,
			sequence,
			request,
			now,
		)

		for _, candidate := range discovered {

			assignedRequest := inferenceCandidateRequest(
				candidate, request,
			)

			resourceID := inferenceGPUReservation(
				node, assignedRequest,
			)

			available, err := gpuReservationAvailable(
				ctx,
				tx,
				node.ID,
				resourceID,
			)

			if err != nil {
				return empty, err
			}

			if !available {
				continue
			}

			if err := scoreInferenceCandidate(
				ctx,
				tx,
				&candidate,
				modelID,
				sequence,
				request,
			); err != nil {

				return empty, err
			}

			candidates = append(
				candidates, candidate,
			)
		}
	}

	selected, found := selectBestInferenceCandidate(
		candidates,
	)

	if !found {
		return empty, errNoInferenceCandidate
	}

	return selected, nil
}
