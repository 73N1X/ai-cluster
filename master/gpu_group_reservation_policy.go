package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
)

func gpuResourceGroupAvailable(
	ctx context.Context,
	tx *sql.Tx,
	workerID string,
	resources []string,
) (bool, error) {

	canonical, err :=
		protocol.CanonicalGPUResourceGroup(resources)

	if err != nil {
		return false, err
	}

	for _, resource := range canonical {

		available, err := gpuReservationAvailable(
			ctx,
			tx,
			workerID,
			resource,
		)

		if err != nil {
			return false, err
		}

		if !available {
			return false, nil
		}
	}

	return true, nil
}
