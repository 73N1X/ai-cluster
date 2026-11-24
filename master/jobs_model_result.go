package main

import (
	"ai-cluster/protocol"
	"fmt"
	"time"
)

const modelJobTimeout = 12 * time.Hour

func validateModelJobResult(
	job *protocol.Job,
	result *protocol.JobResult,
) error {
	if result.Runtime != nil ||
		result.Throughput != nil {
		return fmt.Errorf(
			"unexpected result for model job",
		)
	}

	if result.Status == protocol.JobRunning {
		if result.Model != nil ||
			result.Error != "" {
			return fmt.Errorf(
				"invalid model running state",
			)
		}

		return nil
	}

	model := result.Model

	if model == nil {
		if result.Status == protocol.JobFailed &&
			result.Error != "" {
			return nil
		}

		return fmt.Errorf("missing model result")
	}

	if model.ModelID != job.ModelID {
		return fmt.Errorf("model identity mismatch")
	}

	if model.CatalogSequence != job.CatalogSequence {
		if result.Status != protocol.JobFailed ||
			model.CatalogSequence != 0 ||
			model.Installed ||
			model.Verified {
			return fmt.Errorf(
				"model catalog sequence mismatch",
			)
		}
	}

	if model.DurationMS < 0 ||
		model.DurationMS > modelJobTimeout.Milliseconds() ||
		model.FilesVerified < 0 ||
		model.FilesVerified > 128 ||
		model.TotalBytes < 0 ||
		model.TotalBytes > 256*1024*1024*1024 {
		return fmt.Errorf(
			"invalid model result metadata",
		)
	}

	if model.Verified != model.Installed {
		return fmt.Errorf(
			"inconsistent model verification state",
		)
	}

	if !model.Verified &&
		(model.FilesVerified != 0 ||
			model.TotalBytes != 0) {
		return fmt.Errorf(
			"unexpected verified model inventory",
		)
	}

	switch result.Status {

	case protocol.JobCompleted:
		distribution := masterModelDistribution(
			job.ModelID,
		)

		if masterModelCatalog == nil ||
			masterModelCatalog.Sequence !=
				job.CatalogSequence ||
			distribution == nil {
			return fmt.Errorf(
				"authorized model catalog unavailable",
			)
		}

		if model.FilesVerified !=
			len(distribution.Files) ||
			model.TotalBytes !=
				distribution.DownloadBytes {
			return fmt.Errorf(
				"model inventory mismatch",
			)
		}

		if !model.Installed ||
			!model.Verified ||
			model.FilesVerified == 0 ||
			model.TotalBytes == 0 ||
			result.Error != "" {
			return fmt.Errorf(
				"incomplete model provisioning",
			)
		}

	case protocol.JobFailed:
		if result.Error == "" ||
			model.Installed ||
			model.Verified {
			return fmt.Errorf(
				"invalid model failure",
			)
		}

	default:
		return fmt.Errorf(
			"invalid model job status",
		)
	}

	return nil
}
