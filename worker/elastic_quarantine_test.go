package main

import (
	"ai-cluster/protocol"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func elasticQuarantineTestClaim(
	t *testing.T,
) (string, *elasticExecutionJournal, *protocol.Job) {

	t.Helper()

	dir := t.TempDir()
	job := elasticJournalTestJob(true)

	journal, err := newElasticExecutionClaim(
		dir,
		elasticJournalTestMaster,
		job.WorkerID,
		job,
		time.Now(),
	)

	if err != nil {
		t.Fatal(err)
	}

	return dir, journal, job
}

func elasticQuarantineTestStopped(
	t *testing.T,
	journal *elasticExecutionJournal,
	job *protocol.Job,
) {

	t.Helper()

	send := journal.wrapTransport(
		func(
			ctx context.Context,
			request protocol.ElasticControlRequest,
		) (protocol.ElasticControlResponse, error) {

			return elasticControlledTestResponse(
				true, false, false,
			), nil
		},
	)

	_, err := send(
		context.Background(),
		elasticJournalTestRequest(
			job, protocol.ElasticControlStopped,
		),
	)

	if err != nil {
		t.Fatal(err)
	}
}

func TestElasticQuarantineUnresolvedClaim(t *testing.T) {

	dir, journal, _ := elasticQuarantineTestClaim(t)

	blocked, err := elasticLocalQuarantineRequired(dir)

	if err != nil || !blocked {
		t.Fatalf("blocked=%t err=%v", blocked, err)
	}

	if err := journal.recordLocalClean(); err != nil {
		t.Fatal(err)
	}

	// Local cleanup alone cannot resolve the journal.
	blocked, err = elasticLocalQuarantineRequired(dir)

	if err != nil || !blocked {
		t.Fatalf("blocked=%t err=%v", blocked, err)
	}
}

func TestElasticQuarantineStoppedWithoutEvidence(t *testing.T) {

	dir, journal, job := elasticQuarantineTestClaim(t)

	elasticQuarantineTestStopped(t, journal, job)

	blocked, err := elasticLocalQuarantineRequired(dir)

	if err != nil || !blocked {
		t.Fatal("stopped ACK without cleanup evidence accepted")
	}
}

func TestElasticQuarantineResolvedClaim(t *testing.T) {

	dir, journal, job := elasticQuarantineTestClaim(t)

	if err := journal.recordLocalClean(); err != nil {
		t.Fatal(err)
	}

	elasticQuarantineTestStopped(t, journal, job)

	// Reconstruct state exclusively from disk.
	recovered, err := loadRecoveredElasticJournal(
		journal.dir,
	)

	if err != nil {
		t.Fatal(err)
	}

	resolved, err := recovered.resolved()

	if err != nil || !resolved {
		t.Fatalf("resolved=%t err=%v", resolved, err)
	}

	blocked, err := elasticLocalQuarantineRequired(dir)

	if err != nil || blocked {
		t.Fatalf("blocked=%t err=%v", blocked, err)
	}
}

func TestElasticQuarantineCorruptedEvidence(t *testing.T) {

	dir, journal, job := elasticQuarantineTestClaim(t)

	if err := journal.recordLocalClean(); err != nil {
		t.Fatal(err)
	}

	elasticQuarantineTestStopped(t, journal, job)

	if err := os.WriteFile(
		filepath.Join(
			journal.dir,
			elasticCleanupEvidenceFilename,
		),
		[]byte("{}"),
		0600,
	); err != nil {
		t.Fatal(err)
	}

	blocked, err := elasticLocalQuarantineRequired(dir)

	if err == nil || !blocked {
		t.Fatal("corrupted evidence failed open")
	}
}

func TestElasticQuarantineIncompleteClaim(t *testing.T) {

	dir, journal, _ := elasticQuarantineTestClaim(t)

	if err := os.Remove(
		filepath.Join(journal.dir, "claim.json"),
	); err != nil {
		t.Fatal(err)
	}

	blocked, err := elasticLocalQuarantineRequired(dir)

	if err == nil || !blocked {
		t.Fatal("incomplete claim failed open")
	}
}

func TestElasticQuarantineOrphanAcknowledgement(t *testing.T) {

	dir, journal, job := elasticQuarantineTestClaim(t)

	if err := journal.recordLocalClean(); err != nil {
		t.Fatal(err)
	}

	elasticQuarantineTestStopped(t, journal, job)

	if err := os.Remove(
		journal.intentPath(protocol.ElasticControlStopped),
	); err != nil {
		t.Fatal(err)
	}

	blocked, err := elasticLocalQuarantineRequired(dir)

	if err == nil || !blocked {
		t.Fatal("orphan acknowledgement accepted")
	}
}

func TestElasticQuarantinePolicyIsolation(t *testing.T) {

	dir, journal, job := elasticQuarantineTestClaim(t)

	availability := newAvailabilityController()

	availability.SetBlock(
		availabilityManualPause,
		true,
	)

	err := refreshElasticQuarantine(
		dir, availability,
	)

	if !errors.Is(
		err,
		errElasticLocalCleanupUnconfirmed,
	) || availability.Accepting() {

		t.Fatalf("quarantine not established: %v", err)
	}

	if len(availability.Snapshot().Blocks) != 2 {
		t.Fatal("expected manual pause and quarantine")
	}

	if err := journal.recordLocalClean(); err != nil {
		t.Fatal(err)
	}

	elasticQuarantineTestStopped(t, journal, job)

	if err := refreshElasticQuarantine(
		dir, availability,
	); err != nil {

		t.Fatal(err)
	}

	blocks := availability.Snapshot().Blocks

	if len(blocks) != 1 ||
		blocks[0].Reason != availabilityManualPause ||
		availability.Accepting() {

		t.Fatal("quarantine cleared an unrelated policy")
	}
}

func TestElasticQuarantineCleanupBeforeFinish(t *testing.T) {

	_, journal, job := elasticQuarantineTestClaim(t)

	evidenceWrites := 0

	hooks := elasticControlledExecutionHooks{

		recordClean: func() error {

			evidenceWrites++

			return journal.recordLocalClean()
		},

		control: journal.wrapTransport(
			func(
				ctx context.Context,
				request protocol.ElasticControlRequest,
			) (protocol.ElasticControlResponse, error) {

				switch request.Action {

				case protocol.ElasticControlFinish,
					protocol.ElasticControlStopped:

					clean, err := journal.hasLocalClean()

					if err != nil || !clean {
						t.Fatal("terminal delivery preceded cleanup evidence")
					}

					return elasticControlledTestResponse(
						true,
						request.Action == protocol.ElasticControlStopped,
						request.Action == protocol.ElasticControlFinish,
					), nil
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
				return protocol.InferenceResult{}, true, err
			}

			return protocol.InferenceResult{
				Text: "cleanup evidence test",
			}, true, nil
		},
	}

	outcome, err := runElasticControlledExecution(
		context.Background(),
		job,
		hooks,
		time.Hour,
	)

	if err != nil ||
		!outcome.StoppedAcknowledged ||
		evidenceWrites != 1 {

		t.Fatalf(
			"outcome=%+v writes=%d err=%v",
			outcome, evidenceWrites, err,
		)
	}

	resolved, err := journal.resolved()

	if err != nil || !resolved {
		t.Fatalf("resolved=%t err=%v", resolved, err)
	}
}

func TestElasticQuarantinePersistenceFailure(t *testing.T) {

	_, _, job := elasticQuarantineTestClaim(t)

	expected := errors.New("injected persistence failure")

	terminalSent := false
	evidenceWrites := 0

	hooks := elasticControlledExecutionHooks{

		recordClean: func() error {

			evidenceWrites++

			return expected
		},

		control: func(
			ctx context.Context,
			request protocol.ElasticControlRequest,
		) (protocol.ElasticControlResponse, error) {

			if request.Action == protocol.ElasticControlFinish ||
				request.Action == protocol.ElasticControlStopped {

				terminalSent = true
			}

			return elasticControlledTestResponse(
				false, false, false,
			), nil
		},

		coordinator: func(
			ctx context.Context,
			running func(context.Context) error,
		) (protocol.InferenceResult, bool, error) {

			if err := running(ctx); err != nil {
				return protocol.InferenceResult{}, true, err
			}

			return protocol.InferenceResult{
				Text: "must not be delivered",
			}, true, nil
		},
	}

	outcome, err := runElasticControlledExecution(
		context.Background(),
		job,
		hooks,
		time.Hour,
	)

	if !errors.Is(err, expected) ||
		terminalSent ||
		outcome.StoppedAcknowledged ||
		evidenceWrites != 1 {

		t.Fatalf(
			"outcome=%+v sent=%t writes=%d err=%v",
			outcome, terminalSent, evidenceWrites, err,
		)
	}
}
