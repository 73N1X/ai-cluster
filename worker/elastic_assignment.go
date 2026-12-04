package main

import (
	"ai-cluster/protocol"
	"fmt"
	"strings"
	"time"
)

// Initial CUDA assignment validation.
//
// Not called by the legacy dispatcher and not yet
// advertised as an executable Worker capability.
func validateElasticCUDAJobAssignment(
	job *protocol.Job,
	nodeID string,
	limits protocol.ElasticComputeLimits,
	now time.Time,
) error {

	if err := protocol.ValidateElasticWorkerAssignment(
		job, nodeID, limits, now,
	); err != nil {

		return err
	}

	if !safeRuntimeFilename(job.ModelID) ||
		!modelIDPattern.MatchString(job.ModelID) ||
		!safeRuntimeFilename(job.RuntimeID) {

		return fmt.Errorf(
			"unsafe elastic model or runtime identity",
		)
	}

	if job.Type == protocol.JobElasticInference {

		_, err := buildElasticCUDAExecutionLayout(
			job.Elastic.Plan,
			limits,
		)

		return err
	}

	seenUUIDs := make(map[string]struct{})

	for _, local := range job.Elastic.Local {

		allocation := local.Allocation

		if allocation.Backend != "CUDA" ||
			!protocol.ValidInferenceShardGPUUUID(
				allocation.DeviceID,
			) {

			return fmt.Errorf(
				"invalid elastic participant CUDA device",
			)
		}

		uuid := strings.ToLower(
			allocation.DeviceID,
		)

		if _, exists := seenUUIDs[uuid]; exists {

			return fmt.Errorf(
				"duplicate elastic participant CUDA device",
			)
		}

		seenUUIDs[uuid] = struct{}{}
	}

	return nil
}
