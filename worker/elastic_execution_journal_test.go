package main

import (
	"ai-cluster/protocol"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const elasticJournalTestMaster = "https://master.example.invalid"

func elasticJournalTestJob(
	coordinator bool,
) *protocol.Job {

	job := elasticControlledTestJob(coordinator)

	job.WorkerID = strings.Repeat("c", 32)

	return job
}

func elasticJournalTestClaim(
	t *testing.T,
	coordinator bool,
) (*elasticExecutionJournal, *protocol.Job) {

	t.Helper()

	job := elasticJournalTestJob(coordinator)

	journal, err := newElasticExecutionClaim(
		t.TempDir(),
		elasticJournalTestMaster,
		job.WorkerID,
		job,
		time.Now(),
	)

	if err != nil {
		t.Fatal(err)
	}

	return journal, job
}

func elasticJournalTestRequest(
	job *protocol.Job,
	action string,
) protocol.ElasticControlRequest {

	request := protocol.ElasticControlRequest{
		Version:    protocol.ElasticComputeProtocolVersion,
		JobID:      job.ID,
		PlanSHA256: job.Elastic.PlanSHA256,
		Action:     action,
	}

	if action == protocol.ElasticControlFinish {

		request.Result = &protocol.JobResult{
			JobID:  job.ID,
			Status: protocol.JobCompleted,
			Inference: &protocol.InferenceResult{
				Text: "journal test inference",
			},
		}
	}

	return request
}

func TestElasticExecutionJournalExclusiveClaim(
	t *testing.T,
) {

	job := elasticJournalTestJob(true)

	dir := t.TempDir()

	var wg sync.WaitGroup

	results := make(chan error, 16)

	for i := 0; i < cap(results); i++ {

		wg.Add(1)

		go func() {

			defer wg.Done()

			_, err := newElasticExecutionClaim(
				dir,
				elasticJournalTestMaster,
				job.WorkerID,
				job,
				time.Now(),
			)

			results <- err
		}()
	}

	wg.Wait()

	close(results)

	accepted := 0

	for err := range results {

		if err == nil {

			accepted++

		} else if !errors.Is(
			err,
			errElasticExecutionAlreadyClaimed,
		) {

			t.Fatal(err)
		}
	}

	if accepted != 1 {
		t.Fatalf("exclusive claims accepted=%d", accepted)
	}

	// A reconstructed caller must not execute again.
	_, err := newElasticExecutionClaim(
		dir,
		elasticJournalTestMaster,
		job.WorkerID,
		job,
		time.Now(),
	)

	if !errors.Is(
		err,
		errElasticExecutionAlreadyClaimed,
	) {

		t.Fatalf("repeated claim accepted: %v", err)
	}
}

func TestElasticExecutionJournalIncompleteClaim(
	t *testing.T,
) {

	job := elasticJournalTestJob(true)

	dir := t.TempDir()

	claimDir := filepath.Join(
		jobStorageDir(
			dir,
			elasticJournalTestMaster,
			job.WorkerID,
		),
		"elastic-v2",
		job.ID,
	)

	if err := os.MkdirAll(
		claimDir, 0700,
	); err != nil {

		t.Fatal(err)
	}

	// Simulate an interruption after creating the
	// claim directory but before writing claim.json.
	_, err := newElasticExecutionClaim(
		dir,
		elasticJournalTestMaster,
		job.WorkerID,
		job,
		time.Now(),
	)

	if !errors.Is(
		err,
		errElasticExecutionAlreadyClaimed,
	) {

		t.Fatal("incomplete claim was reused")
	}
}

func TestElasticExecutionJournalWriteAhead(
	t *testing.T,
) {

	journal, job := elasticJournalTestClaim(t, true)

	sends := 0

	transport := journal.wrapTransport(
		func(
			ctx context.Context,
			request protocol.ElasticControlRequest,
		) (protocol.ElasticControlResponse, error) {

			sends++

			data, err := readElasticJournalRecord(
				journal.intentPath(request.Action),
			)

			if err != nil {

				t.Fatal("network send preceded journal intent")
			}

			var persisted protocol.ElasticControlRequest

			if err := decodeElasticJournalRecord(
				data, &persisted,
			); err != nil {

				t.Fatal(err)
			}

			if persisted.JobID != job.ID ||
				persisted.PlanSHA256 != job.Elastic.PlanSHA256 ||
				persisted.Action != request.Action {

				t.Fatal("persisted request identity mismatch")
			}

			return elasticControlledTestResponse(
				true,
				request.Action == protocol.ElasticControlStopped,
				request.Action == protocol.ElasticControlFinish,
			), nil
		},
	)

	ctx := context.Background()

	finish := elasticJournalTestRequest(
		job, protocol.ElasticControlFinish,
	)

	for i := 0; i < 2; i++ {

		response, err := transport(ctx, finish)

		if err != nil || !response.ResultAccepted {
			t.Fatalf("finish failed: %v", err)
		}
	}

	if sends != 1 {

		t.Fatal("acknowledged intent unnecessarily resent")
	}

	conflict := elasticJournalTestRequest(
		job, protocol.ElasticControlFinish,
	)

	conflict.Result.Inference.Text = "different result"

	if _, err := transport(
		ctx, conflict,
	); !errors.Is(err, errElasticJournalConflict) {

		t.Fatalf("conflicting finish accepted: %v", err)
	}

	failed := elasticJournalTestRequest(
		job, protocol.ElasticControlFailed,
	)

	if _, err := transport(
		ctx, failed,
	); !errors.Is(err, errElasticJournalConflict) {

		t.Fatalf("finish overwritten by failure: %v", err)
	}

	stopped := elasticJournalTestRequest(
		job, protocol.ElasticControlStopped,
	)

	response, err := transport(ctx, stopped)

	if err != nil || !response.Finalized {
		t.Fatalf("stopped failed: %v", err)
	}

	if sends != 2 {
		t.Fatalf("unexpected send count: %d", sends)
	}

	ack, err := journal.loadAck(stopped)

	if err != nil || ack == nil || !ack.Stop {

		t.Fatal("stopped acknowledgement not persisted")
	}
}

func TestElasticExecutionJournalAmbiguousFinish(
	t *testing.T,
) {

	journal, job := elasticJournalTestClaim(t, true)

	sends := 0

	transport := journal.wrapTransport(
		func(
			ctx context.Context,
			request protocol.ElasticControlRequest,
		) (protocol.ElasticControlResponse, error) {

			sends++

			if sends == 1 {

				return protocol.ElasticControlResponse{},
					errors.New("simulated lost response")
			}

			return elasticControlledTestResponse(
				true, false, true,
			), nil
		},
	)

	ctx := context.Background()

	finish := elasticJournalTestRequest(
		job, protocol.ElasticControlFinish,
	)

	if _, err := transport(ctx, finish); err == nil {

		t.Fatal("ambiguous finish reported success")
	}

	ack, err := journal.loadAck(finish)

	if err != nil || ack != nil {

		t.Fatal("ack fabricated after transport failure")
	}

	stopped := elasticJournalTestRequest(
		job, protocol.ElasticControlStopped,
	)

	if _, err := transport(
		ctx, stopped,
	); !errors.Is(err, errElasticJournalConflict) {

		t.Fatalf("stopped bypassed finish acknowledgement: %v", err)
	}

	failed := elasticJournalTestRequest(
		job, protocol.ElasticControlFailed,
	)

	if _, err := transport(
		ctx, failed,
	); !errors.Is(err, errElasticJournalConflict) {

		t.Fatalf("ambiguous finish overwritten: %v", err)
	}

	response, err := transport(ctx, finish)

	if err != nil || !response.ResultAccepted {

		t.Fatalf("identical finish retry failed: %v", err)
	}

	if sends != 2 {

		t.Fatalf("unexpected send count: %d", sends)
	}
}

func TestElasticExecutionJournalCorruption(
	t *testing.T,
) {

	journal, job := elasticJournalTestClaim(t, true)

	finish := elasticJournalTestRequest(
		job, protocol.ElasticControlFinish,
	)

	// Simulate a torn or corrupted persistent write.
	if err := os.WriteFile(
		journal.intentPath(finish.Action),
		[]byte(`{"version":`),
		0600,
	); err != nil {

		t.Fatal(err)
	}

	sent := false

	transport := journal.wrapTransport(
		func(
			ctx context.Context,
			request protocol.ElasticControlRequest,
		) (protocol.ElasticControlResponse, error) {

			sent = true

			return elasticControlledTestResponse(
				true, false, true,
			), nil
		},
	)

	if _, err := transport(
		context.Background(),
		finish,
	); err == nil || sent {

		t.Fatal("corrupted journal transmitted a request")
	}
}

func TestElasticExecutionJournalUncertainCleanup(
	t *testing.T,
) {

	journal, job := elasticJournalTestClaim(t, true)

	hooks := elasticControlledExecutionHooks{

		control: journal.wrapTransport(
			func(
				ctx context.Context,
				request protocol.ElasticControlRequest,
			) (protocol.ElasticControlResponse, error) {

				if request.Action ==
					protocol.ElasticControlFailed {

					return elasticControlledTestResponse(
						true, false, false,
					), nil
				}

				if request.Action ==
					protocol.ElasticControlStopped {

					t.Fatal("uncertain cleanup sent stopped")
				}

				return elasticControlledTestResponse(
					false, false, false,
				), nil
			},
		),

		coordinator: func(
			ctx context.Context,
			running func(context.Context) error,
		) (protocol.InferenceResult, bool, error) {

			if err := running(ctx); err != nil {

				return protocol.InferenceResult{},
					false, err
			}

			return protocol.InferenceResult{},
				false,
				errors.New("cleanup unconfirmed")
		},
	}

	outcome, err := runElasticControlledExecution(
		context.Background(),
		job,
		hooks,
		time.Hour,
	)

	if err == nil ||
		outcome.LocalClean ||
		outcome.StoppedAcknowledged {

		t.Fatalf("outcome=%+v err=%v", outcome, err)
	}

	if _, err := os.Stat(
		journal.ackPath(protocol.ElasticControlFailed),
	); err != nil {

		t.Fatal("failure acknowledgement missing")
	}

	if _, err := os.Stat(
		journal.intentPath(protocol.ElasticControlStopped),
	); !os.IsNotExist(err) {

		t.Fatal("uncertain cleanup persisted stopped")
	}
}
