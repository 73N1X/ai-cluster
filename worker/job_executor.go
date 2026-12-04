package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"log"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var remoteJobs = make(chan protocol.Job, 1)
var remoteExecutorReady atomic.Bool

var activeRemoteReservations remoteJobReservations

func validRemoteJob(
	job protocol.Job,
	nodeID string,
) bool {
	if !validSecret(job.ID) ||
		job.Status != protocol.JobDispatched ||
		job.WorkerID != nodeID ||
		!time.Now().Before(job.ExpiresAt) {
		return false
	}

	if isDistributedInferenceJob(job) {
		return validDistributedInferenceAssignment(
			job, nodeID,
		)
	}

	if job.Distributed != nil {
		return false
	}

	if job.Type != protocol.JobInference &&
		job.Inference != nil {
		return false
	}

	if job.Inference != nil &&
		(len(job.Inference.ShardGPUUUIDs) != 0 ||
			job.Inference.ShardPlan != nil) {

		if !validShardedInferenceAssignment(job) {
			return false
		}

	} else {

		if job.GPUResourceID != "" {

			if !protocol.ValidGPUResourceID(job.GPUResourceID) ||
				job.Type != protocol.JobInference ||
				job.Inference == nil ||
				job.Inference.BenchmarkProfile != "" ||
				!protocol.ValidInferenceGPUUUID(
					job.Inference.GPUUUID,
				) {

				return false
			}
		}

	}

	switch job.Type {

	case protocol.JobBenchmark:
		return job.TargetNodeID != nodeID &&
			job.RuntimeID == "" &&
			job.ModelID == "" &&
			job.CatalogSequence == 0 &&
			workerHostname.MatchString(
				"cluster-"+job.TargetNodeID,
			)

	case protocol.JobRuntimeProvision:
		return job.TargetNodeID == nodeID &&
			safeRuntimeFilename(job.RuntimeID) &&
			job.ModelID == "" &&
			job.CatalogSequence > 0 &&
			job.ExpiresAt.Sub(job.CreatedAt) > 0 &&
			job.ExpiresAt.Sub(job.CreatedAt) <= 2*time.Hour

	case protocol.JobModelProvision:
		return job.TargetNodeID == nodeID &&
			job.RuntimeID == "" &&
			modelIDPattern.MatchString(job.ModelID) &&
			safeRuntimeFilename(job.ModelID) &&
			job.CatalogSequence > 0 &&
			job.ExpiresAt.Sub(job.CreatedAt) > 0 &&
			job.ExpiresAt.Sub(job.CreatedAt) <= 12*time.Hour

	case protocol.JobInference:
		return job.TargetNodeID == nodeID &&
			job.RuntimeID == "" &&
			modelIDPattern.MatchString(job.ModelID) &&
			safeRuntimeFilename(job.ModelID) &&
			job.CatalogSequence > 0 &&
			job.ExpiresAt.Sub(job.CreatedAt) > 0 &&
			job.ExpiresAt.Sub(job.CreatedAt) <= 12*time.Minute &&
			protocol.ValidateInferenceRequest(job.Inference) == nil

	default:
		return false
	}
}

func offerRemoteJob(job *protocol.Job, nodeID string) {
	if job == nil || benchmarkEnabled ||
		!workerAvailability.Accepting() {
		return
	}

	if !validRemoteJob(*job, nodeID) {
		log.Print("Invalid remote job rejected")
		return
	}

	select {
	case remoteJobs <- *job:
	default:
		// Master will redeliver the pending job.
	}
}

func submitRemoteJobResult(
	ctx context.Context,
	master, token string,
	result protocol.JobResult,
) error {
	for ctx.Err() == nil {
		status, err := post(
			ctx,
			master,
			token,
			"/api/v1/nodes/jobs/result",
			result,
			200,
			nil,
		)

		if err == nil {
			return nil
		}

		if status == 400 ||
			status == 401 ||
			status == 403 ||
			status == 404 ||
			status == 409 {
			return err
		}

		log.Printf(
			"Job result delivery failed: %v",
			err,
		)

		select {
		case <-ctx.Done():
			return ctx.Err()

		case <-time.After(5 * time.Second):
		}
	}

	return ctx.Err()
}

func (n *NetworkManager) resolveJobTarget(
	ctx context.Context,
	nodeID string,
) (string, error) {
	lc, err := n.server.LocalClient()
	if err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(
		ctx, 5*time.Second,
	)
	defer cancel()

	status, err := lc.Status(ctx)
	if err != nil {
		return "", err
	}

	hostname := "cluster-" + nodeID

	var address string

	for _, peer := range status.Peer {
		if !peer.Online ||
			peer.HostName != hostname {
			continue
		}

		for _, ip := range peer.TailscaleIPs {
			if !ip.Is4() ||
				ip.String() == n.Address {
				continue
			}

			if address != "" {
				return "", fmt.Errorf(
					"ambiguous benchmark destination",
				)
			}

			address = ip.String()
		}
	}

	if address == "" {
		return "", fmt.Errorf(
			"target unavailable in private network",
		)
	}

	return address, nil
}

func (n *NetworkManager) executeRemoteJob(
	ctx context.Context,
	master, token, nodeID, dir string,
	configDir string,
	job protocol.Job,
) {
	if ctx.Err() != nil ||
		!validRemoteJob(job, nodeID) {
		return
	}

	workCtx, releaseAdmission, admitted :=
		workerAvailability.BeginContext(ctx)

	if !admitted {
		log.Print("Remote execution deferred: Worker unavailable")
		return
	}

	defer releaseAdmission()

	if isDistributedInferenceJob(job) {

		n.executeDistributedJob(
			workCtx,
			master,
			token,
			nodeID,
			configDir,
			job,
			releaseAdmission,
		)

		return
	}

	ctx, cancel := context.WithDeadline(
		ctx, job.ExpiresAt,
	)
	defer cancel()

	workCtx, cancelWork := context.WithDeadline(
		workCtx, job.ExpiresAt,
	)
	defer cancelWork()

	sharedMaintenance :=
		job.GPUResourceID != "" &&
			!isShardedInferenceJob(job)

	releaseMaintenance, gateErr :=
		acquireMaintenanceContext(
			workCtx,
			&maintenanceGate,
			sharedMaintenance,
		)

	if gateErr != nil {
		return
	}

	defer releaseMaintenance()

	if ctx.Err() != nil || workCtx.Err() != nil {
		return
	}

	if job.Type == protocol.JobRuntimeProvision ||
		job.Type == protocol.JobModelProvision {

		if err := drainInferenceManagers(); err != nil {

			log.Printf(
				"Provisioning blocked by inference cleanup: %v",
				err,
			)

			return
		}
	}

	journal, err := loadJobJournal(dir, job.ID)

	recovered := err == nil

	if err != nil && !os.IsNotExist(err) {
		log.Printf("Job journal rejected: %v", err)
		return
	}

	if recovered {
		if journal.Job.GPUResourceID != job.GPUResourceID ||
			journal.Job.WorkerID != job.WorkerID ||
			journal.Job.TargetNodeID != job.TargetNodeID ||
			journal.Job.Type != job.Type ||
			journal.Job.RuntimeID != job.RuntimeID ||
			journal.Job.ModelID != job.ModelID ||
			!reflect.DeepEqual(
				journal.Job.Inference,
				job.Inference,
			) ||

			journal.Job.CatalogSequence != job.CatalogSequence ||
			!journal.Job.CreatedAt.Equal(job.CreatedAt) ||
			!journal.Job.ExpiresAt.Equal(job.ExpiresAt) {
			log.Print("Job identity conflict")
			return
		}

		if journal.Result != nil {

			releaseMaintenance()
			releaseAdmission()

			err := submitRemoteJobResult(
				ctx, master, token, *journal.Result,
			)

			if err != nil {
				log.Printf(
					"Stored job result: %v", err,
				)
			}

			return
		}
	} else {
		journal = &jobJournal{Job: job}

		if err := saveJobJournal(
			dir, *journal,
		); err != nil {
			log.Printf("Job persistence failed: %v", err)
			return
		}
	}

	if workCtx.Err() != nil {
		return
	}

	running := protocol.JobResult{
		JobID:  job.ID,
		Status: protocol.JobRunning,
	}

	if err := submitRemoteJobResult(
		workCtx, master, token, running,
	); err != nil {
		log.Printf("Job start rejected: %v", err)
		return
	}

	result := protocol.JobResult{
		JobID:  job.ID,
		Status: protocol.JobFailed,
	}

	if job.Type == protocol.JobRuntimeProvision {

		log.Printf(
			"Runtime job running: %s | runtime=%s | sequence=%d | recovered=%t",
			job.ID,
			job.RuntimeID,
			job.CatalogSequence,
			recovered,
		)

		runtimeResult, err := provisionRuntime(
			workCtx,
			job.RuntimeID,
			job.CatalogSequence,
			configDir,
		)

		result.Runtime = &runtimeResult

		if err != nil {
			result.Error = err.Error()
		} else {
			result.Status = protocol.JobCompleted
		}

		// Preserve the unfinished journal if the Worker
		// is shutting down. Recovery can reuse the cache.
		if ctx.Err() != nil {
			log.Print("Runtime provisioning interrupted; journal retained")
			return
		}

	} else if job.Type == protocol.JobModelProvision {

		log.Printf(
			"Model job running: %s | model=%s | sequence=%d | recovered=%t",
			job.ID,
			job.ModelID,
			job.CatalogSequence,
			recovered,
		)

		modelResult, err := provisionModel(
			workCtx,
			job.ModelID,
			job.CatalogSequence,
			configDir,
		)

		result.Model = &modelResult

		if err != nil {
			result.Error = err.Error()
		} else {
			result.Status = protocol.JobCompleted
		}

		if ctx.Err() != nil {
			log.Print(
				"Model provisioning interrupted; journal retained",
			)
			return
		}

	} else if job.Type == protocol.JobInference {

		if recovered {
			result.Error = "Worker interrupted before inference completion"

		} else if time.Until(job.ExpiresAt) < time.Minute {
			result.Error = "Insufficient inference execution time"

		} else {

			log.Printf(
				"Inference job running: %s | model=%s",
				job.ID,
				job.ModelID,
			)

			executionDeadline := job.ExpiresAt.Add(
				-30 * time.Second,
			)

			executionCtx, executionCancel :=
				context.WithDeadline(
					workCtx,
					executionDeadline,
				)

			var inferenceResult protocol.InferenceResult

			var err error
			streamCleanup := func() {}

			cancellationCleanup := func() {}

			if job.Inference.BenchmarkProfile != "" {

				var cleanup func()

				cleanup, err =
					activeBenchmarkCancellations.Register(
						job.ID,
						executionCancel,
					)

				if err == nil {
					cancellationCleanup = cleanup
				}
			}

			if err == nil &&
				(job.Inference.Stream ||
					len(job.Inference.Messages) != 0) {
				executionCtx, streamCleanup, err =
					beginWorkerInferenceStream(
						executionCtx,
						job.ID,
					)
			}

			if err != nil {
				// Do not execute without a valid stream transport.
			} else if isShardedInferenceJob(job) {

				inferenceResult, err = executeShardedInference(
					executionCtx,
					configDir,
					job.ModelID,
					job.CatalogSequence,
					job.Inference,
				)

			} else {

				var manager *inferenceEngineManager
				manager, err = prepareInferenceJobManager(
					job.GPUResourceID,
				)

				if err == nil {

					inferenceResult, err = manager.Execute(
						executionCtx,
						configDir,
						job.ModelID,
						job.CatalogSequence,
						job.Inference,
					)
				}

			}

			if err == nil {
				err = finalizeWorkerInferenceStream(executionCtx)
			}

			streamCleanup()

			executionCancel()

			cancellationCleanup()

			if err != nil {
				result.Error = err.Error()
			} else {
				result.Inference = &inferenceResult
				result.Status = protocol.JobCompleted
			}
		}

	} else if recovered {
		result.Error = "Worker interrupted before job completion"
	} else {
		address, err := n.resolveJobTarget(
			workCtx, job.TargetNodeID,
		)

		if err != nil {
			result.Error = err.Error()
		} else if time.Until(job.ExpiresAt) < 130*time.Second {
			result.Error = "Insufficient job execution time"
		} else {
			log.Printf(
				"Remote job running: %s | target=%s",
				job.ID, job.TargetNodeID,
			)

			measurement := n.benchmarkPeer(
				workCtx, job.TargetNodeID, address,
			)

			result.Throughput = &measurement

			if measurement.Upload.Completed &&
				measurement.Download.Completed {
				result.Status = protocol.JobCompleted
			} else {
				result.Error = "Benchmark transfer incomplete"
			}
		}
	}

	if workCtx.Err() == context.Canceled &&
		ctx.Err() == nil &&
		result.Status != protocol.JobCompleted {

		result.Status = protocol.JobFailed
		result.Error = "Execution interrupted by local resource policy"
	}

	if len(result.Error) > 512 {
		result.Error = result.Error[:512]
	}

	journal.Result = &result

	if err := saveJobJournal(
		dir, *journal,
	); err != nil {
		log.Printf("Job result persistence failed: %v", err)
		return
	}

	releaseMaintenance()
	releaseAdmission()

	if err := submitRemoteJobResult(
		ctx, master, token, result,
	); err != nil {
		log.Printf(
			"Job result retained locally: %v",
			err,
		)

		return
	}

	log.Printf(
		"Remote job confirmed: %s | %s",
		job.ID, result.Status,
	)
}

func (n *NetworkManager) runRemoteJobs(
	ctx context.Context,
	master, token, nodeID, configDir string,
) {
	elasticTransport :=
		newElasticHTTPControlTransport(master, token)

	if err := serviceElasticRecovery(
		ctx, configDir, master, nodeID, elasticTransport,
	); err != nil {

		log.Printf("Elastic recovery: %v", err)
	}

	dir := jobStorageDir(
		configDir, master, nodeID,
	)

	entries, err := os.ReadDir(dir)

	if err != nil && !os.IsNotExist(err) {
		log.Printf("Job recovery failed: %v", err)
	}

	for _, entry := range entries {
		if ctx.Err() != nil {
			return
		}

		if !entry.Type().IsRegular() ||
			!strings.HasSuffix(entry.Name(), ".json") {
			continue
		}

		id := strings.TrimSuffix(
			entry.Name(), ".json",
		)

		if !validSecret(id) {
			continue
		}

		journal, err := loadJobJournal(dir, id)
		if err != nil {
			log.Printf("Job recovery: %v", err)
			continue
		}

		if time.Now().After(journal.Job.ExpiresAt) {
			_ = os.Remove(jobJournalPath(dir, id))
			continue
		}

		n.executeRemoteJob(
			ctx, master, token,
			nodeID, dir, configDir, journal.Job,
		)
	}

	var executions sync.WaitGroup

	remoteExecutorReady.Store(true)

	defer func() {

		remoteExecutorReady.Store(false)

		executions.Wait()
	}()

	log.Print("Concurrent remote job executor ready")

	recoveryTicker := time.NewTicker(15 * time.Second)
	defer recoveryTicker.Stop()

	for {

		select {

		case <-ctx.Done():

			return

		case <-recoveryTicker.C:

			for _, block := range workerAvailability.Snapshot().Blocks {

				if block.Reason == availabilityElasticQuarantine {

					if err := serviceElasticRecovery(
						ctx, configDir, master, nodeID, elasticTransport,
					); err != nil {

						log.Printf("Elastic recovery pending: %v", err)
					}

					break
				}
			}

		case job := <-remoteJobs:

			if ctx.Err() != nil {
				return
			}

			if !validRemoteJob(job, nodeID) {
				continue
			}

			if !workerAvailability.Accepting() {
				continue
			}

			if !activeRemoteReservations.Acquire(job) {

				// Duplicate delivery or conflicting local
				// reservation. The Master may redeliver.
				continue
			}

			executions.Add(1)

			go func(job protocol.Job) {

				defer executions.Done()

				defer activeRemoteReservations.Release(
					job.ID,
				)

				n.executeRemoteJob(
					ctx,
					master,
					token,
					nodeID,
					dir,
					configDir,
					job,
				)

			}(job)
		}
	}
}
