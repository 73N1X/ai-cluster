package main

import (
	"ai-cluster/protocol"
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestElasticRecoveryReplay(t *testing.T) {

	for _, action := range []string{
		protocol.ElasticControlFinish,
		protocol.ElasticControlFailed,
		protocol.ElasticControlStopped,
	} {
		t.Run(action, func(t *testing.T) {
			dir, journal, job := elasticQuarantineTestClaim(t)

			if err := journal.recordLocalClean(); err != nil {
				t.Fatal(err)
			}

			original := elasticJournalTestRequest(job, action)

			lost := journal.wrapTransport(
				func(
					context.Context,
					protocol.ElasticControlRequest,
				) (protocol.ElasticControlResponse, error) {
					return protocol.ElasticControlResponse{},
						errors.New("lost response")
				},
			)

			if _, err := lost(
				context.Background(), original,
			); err == nil {
				t.Fatal("lost response reported success")
			}

			var actions []string

			transport := func(
				ctx context.Context,
				request protocol.ElasticControlRequest,
			) (protocol.ElasticControlResponse, error) {
				actions = append(actions, request.Action)

				if request.Action == action &&
					!reflect.DeepEqual(request, original) {
					t.Fatal("recovered payload changed")
				}

				return elasticControlledTestResponse(
					true,
					request.Action == protocol.ElasticControlStopped,
					request.Action == protocol.ElasticControlFinish,
				), nil
			}

			if err := recoverElasticNamespace(
				context.Background(),
				dir,
				elasticJournalTestMaster,
				job.WorkerID,
				transport,
			); err != nil {
				t.Fatal(err)
			}

			expected := []string{action}

			if action != protocol.ElasticControlStopped {
				expected = append(
					expected,
					protocol.ElasticControlStopped,
				)
			}

			if !reflect.DeepEqual(actions, expected) {
				t.Fatalf("actions=%v want=%v", actions, expected)
			}

			blocked, err := elasticLocalQuarantineRequired(dir)
			if err != nil || blocked {
				t.Fatalf("blocked=%t err=%v", blocked, err)
			}

			actions = nil

			if err := recoverElasticNamespace(
				context.Background(),
				dir,
				elasticJournalTestMaster,
				job.WorkerID,
				transport,
			); err != nil {
				t.Fatal(err)
			}

			if len(actions) != 0 {
				t.Fatal("resolved journal was replayed")
			}
		})
	}
}

func TestElasticRecoveryUncertainCleanup(t *testing.T) {
	_, journal, job := elasticQuarantineTestClaim(t)

	err := reconcileRecoveredElasticJournal(
		context.Background(),
		journal,
		job.WorkerID,
		func(
			context.Context,
			protocol.ElasticControlRequest,
		) (protocol.ElasticControlResponse, error) {
			t.Fatal("unconfirmed cleanup sent control request")
			return protocol.ElasticControlResponse{}, nil
		},
	)

	if !errors.Is(err, errElasticLocalCleanupUnconfirmed) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestElasticRecoveryMissingResult(t *testing.T) {
	_, journal, job := elasticQuarantineTestClaim(t)

	if err := journal.recordLocalClean(); err != nil {
		t.Fatal(err)
	}

	var actions []string

	err := reconcileRecoveredElasticJournal(
		context.Background(),
		journal,
		job.WorkerID,
		func(
			ctx context.Context,
			request protocol.ElasticControlRequest,
		) (protocol.ElasticControlResponse, error) {

			actions = append(actions, request.Action)

			return elasticControlledTestResponse(
				request.Action != protocol.ElasticControlPoll,
				false,
				false,
			), nil
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	expected := []string{
		protocol.ElasticControlPoll,
		protocol.ElasticControlFailed,
		protocol.ElasticControlStopped,
	}

	if !reflect.DeepEqual(actions, expected) {
		t.Fatalf("actions=%v want=%v", actions, expected)
	}
}

func TestElasticRecoveryExpiredClaim(t *testing.T) {
	dir := t.TempDir()
	job := elasticJournalTestJob(true)

	now := time.Now()
	job.ExpiresAt = now.Add(-time.Minute)

	journal, err := newElasticExecutionClaim(
		dir,
		elasticJournalTestMaster,
		job.WorkerID,
		job,
		now.Add(-2*time.Minute),
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := journal.recordLocalClean(); err != nil {
		t.Fatal(err)
	}

	var actions []string

	err = recoverElasticNamespace(
		context.Background(),
		dir,
		elasticJournalTestMaster,
		job.WorkerID,
		func(
			ctx context.Context,
			request protocol.ElasticControlRequest,
		) (protocol.ElasticControlResponse, error) {

			actions = append(actions, request.Action)

			return elasticControlledTestResponse(
				true, false, false,
			), nil
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	expected := []string{
		protocol.ElasticControlPoll,
		protocol.ElasticControlStopped,
	}

	if !reflect.DeepEqual(actions, expected) {
		t.Fatalf("actions=%v want=%v", actions, expected)
	}

	blocked, err := elasticLocalQuarantineRequired(dir)
	if err != nil || blocked {
		t.Fatalf("blocked=%t err=%v", blocked, err)
	}
}
