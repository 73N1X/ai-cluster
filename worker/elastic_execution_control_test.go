package main

import (
	"ai-cluster/protocol"
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func elasticControlledTestJob(
	coordinator bool,
) *protocol.Job {

	job := &protocol.Job{
		ID:        strings.Repeat("a", 64),
		Status:    protocol.JobDispatched,
		Type:      protocol.JobElasticRPCParticipant,
		ExpiresAt: time.Now().Add(5 * time.Minute),

		Elastic: &protocol.ElasticWorkerAssignment{
			PlanSHA256: strings.Repeat("b", 64),
			Role:       protocol.ElasticComputeRoleParticipant,
		},
	}

	if coordinator {

		job.Type = protocol.JobElasticInference

		job.Elastic.Role =
			protocol.ElasticComputeRoleCoordinator
	}

	return job
}

func elasticControlledTestResponse(
	stop bool,
	finalized bool,
	accepted bool,
) protocol.ElasticControlResponse {

	return protocol.ElasticControlResponse{
		Version:        protocol.ElasticComputeProtocolVersion,
		Status:         "ok",
		Stop:           stop,
		Finalized:      finalized,
		ResultAccepted: accepted,
	}
}

func TestElasticExecutionControlCoordinatorSuccess(
	t *testing.T,
) {

	job := elasticControlledTestJob(true)

	var actions []string

	hooks := elasticControlledExecutionHooks{

		control: func(
			ctx context.Context,
			request protocol.ElasticControlRequest,
		) (protocol.ElasticControlResponse, error) {

			actions = append(actions, request.Action)

			if request.JobID != job.ID ||
				request.PlanSHA256 != job.Elastic.PlanSHA256 {

				return protocol.ElasticControlResponse{},
					errors.New("control scope mismatch")
			}

			switch request.Action {

			case protocol.ElasticControlFinish:

				if request.Result == nil ||
					request.Result.Inference == nil ||
					request.Result.Inference.Text != "test output" {

					return protocol.ElasticControlResponse{},
						errors.New("missing inference result")
				}

				return elasticControlledTestResponse(
					true, false, true,
				), nil

			case protocol.ElasticControlStopped:

				return elasticControlledTestResponse(
					true, true, false,
				), nil

			default:

				return elasticControlledTestResponse(
					false, false, false,
				), nil
			}
		},

		coordinator: func(
			ctx context.Context,
			running func(context.Context) error,
		) (protocol.InferenceResult, bool, error) {

			if err := running(ctx); err != nil {

				return protocol.InferenceResult{},
					true, err
			}

			return protocol.InferenceResult{
				Text: "test output",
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
		!outcome.LocalClean ||
		!outcome.ResultAccepted ||
		!outcome.StoppedAcknowledged ||
		!outcome.Finalized {

		t.Fatalf("outcome=%+v err=%v", outcome, err)
	}

	expected := []string{
		protocol.ElasticControlPoll,
		protocol.ElasticControlRunning,
		protocol.ElasticControlFinish,
		protocol.ElasticControlStopped,
	}

	if !reflect.DeepEqual(actions, expected) {

		t.Fatalf("unexpected actions: %v", actions)
	}
}

func TestElasticExecutionControlParticipantStop(
	t *testing.T,
) {

	job := elasticControlledTestJob(false)

	var mu sync.Mutex
	ready := false
	stopped := false

	hooks := elasticControlledExecutionHooks{

		control: func(
			ctx context.Context,
			request protocol.ElasticControlRequest,
		) (protocol.ElasticControlResponse, error) {

			mu.Lock()

			defer mu.Unlock()

			switch request.Action {

			case protocol.ElasticControlPoll:

				return elasticControlledTestResponse(
					ready, false, false,
				), nil

			case protocol.ElasticControlReady:

				ready = true

				return elasticControlledTestResponse(
					false, false, false,
				), nil

			case protocol.ElasticControlStopped:

				stopped = true

				return elasticControlledTestResponse(
					true, true, false,
				), nil

			default:

				return protocol.ElasticControlResponse{},
					errors.New("unexpected participant action")
			}
		},

		participant: func(
			ctx context.Context,
			onReady func(context.Context) error,
		) (bool, error) {

			if err := onReady(ctx); err != nil {
				return true, err
			}

			<-ctx.Done()

			return true, context.Cause(ctx)
		},
	}

	parent, cancel := context.WithTimeout(
		context.Background(),
		3*time.Second,
	)

	defer cancel()

	outcome, err := runElasticControlledExecution(
		parent,
		job,
		hooks,
		time.Millisecond,
	)

	if err != nil ||
		!ready ||
		!stopped ||
		!outcome.LocalClean ||
		!outcome.StoppedAcknowledged ||
		!outcome.Finalized {

		t.Fatalf("outcome=%+v err=%v", outcome, err)
	}
}

func TestElasticExecutionControlFailureCleanup(
	t *testing.T,
) {

	for _, clean := range []bool{
		true, false,
	} {

		name := "uncertain"

		if clean {
			name = "confirmed"
		}

		t.Run(name, func(t *testing.T) {

			job := elasticControlledTestJob(true)

			failed := false
			stopped := false
			finished := false

			hooks := elasticControlledExecutionHooks{

				control: func(
					ctx context.Context,
					request protocol.ElasticControlRequest,
				) (protocol.ElasticControlResponse, error) {

					switch request.Action {

					case protocol.ElasticControlFailed:

						failed = true

						return elasticControlledTestResponse(
							true, false, false,
						), nil

					case protocol.ElasticControlStopped:

						stopped = true

						return elasticControlledTestResponse(
							true, false, false,
						), nil

					case protocol.ElasticControlFinish:

						finished = true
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

						return protocol.InferenceResult{},
							clean, err
					}

					return protocol.InferenceResult{},
						clean,
						errors.New("synthetic executor failure")
				},
			}

			outcome, err := runElasticControlledExecution(
				context.Background(),
				job,
				hooks,
				time.Hour,
			)

			if err == nil ||
				!failed ||
				finished ||
				stopped != clean ||
				outcome.LocalClean != clean ||
				outcome.StoppedAcknowledged != clean {

				t.Fatalf(
					"outcome=%+v failed=%v stopped=%v err=%v",
					outcome,
					failed,
					stopped,
					err,
				)
			}
		})
	}
}

func TestElasticExecutionControlLostFinishResponse(
	t *testing.T,
) {

	job := elasticControlledTestJob(true)

	var actions []string

	hooks := elasticControlledExecutionHooks{

		control: func(
			ctx context.Context,
			request protocol.ElasticControlRequest,
		) (protocol.ElasticControlResponse, error) {

			actions = append(actions, request.Action)

			if request.Action ==
				protocol.ElasticControlFinish {

				return protocol.ElasticControlResponse{},
					errors.New("finish response lost")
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

				return protocol.InferenceResult{},
					true, err
			}

			return protocol.InferenceResult{
				Text: "possibly accepted output",
			}, true, nil
		},
	}

	outcome, err := runElasticControlledExecution(
		context.Background(),
		job,
		hooks,
		time.Hour,
	)

	if !errors.Is(err, errElasticControlLost) ||
		!outcome.LocalClean ||
		outcome.StoppedAcknowledged ||
		outcome.ResultAccepted {

		t.Fatalf("outcome=%+v err=%v", outcome, err)
	}

	expected := []string{
		protocol.ElasticControlPoll,
		protocol.ElasticControlRunning,
		protocol.ElasticControlFinish,
	}

	if !reflect.DeepEqual(actions, expected) {

		t.Fatalf(
			"ambiguous finish incorrectly overwritten: %v",
			actions,
		)
	}
}

func TestElasticExecutionControlInitialRejection(
	t *testing.T,
) {

	for _, mode := range []string{
		"network-error",
		"wrong-version",
		"invalid-finalization",
		"master-stop",
	} {

		t.Run(mode, func(t *testing.T) {

			job := elasticControlledTestJob(true)

			launched := false

			hooks := elasticControlledExecutionHooks{

				control: func(
					ctx context.Context,
					request protocol.ElasticControlRequest,
				) (protocol.ElasticControlResponse, error) {

					if request.Action ==
						protocol.ElasticControlStopped {

						return elasticControlledTestResponse(
							true, true, false,
						), nil
					}

					switch mode {

					case "network-error":

						return protocol.ElasticControlResponse{},
							errors.New("network failure")

					case "wrong-version":

						response :=
							elasticControlledTestResponse(
								false, false, false,
							)

						response.Version++

						return response, nil

					case "invalid-finalization":

						return elasticControlledTestResponse(
							false, true, false,
						), nil

					default:

						return elasticControlledTestResponse(
							true, false, false,
						), nil
					}
				},

				coordinator: func(
					ctx context.Context,
					running func(context.Context) error,
				) (protocol.InferenceResult, bool, error) {

					launched = true

					return protocol.InferenceResult{},
						true, nil
				},
			}

			outcome, err := runElasticControlledExecution(
				context.Background(),
				job,
				hooks,
				time.Hour,
			)

			if launched {

				t.Fatal("executor launched after initial rejection")
			}

			if mode == "master-stop" {

				if err != nil ||
					!outcome.StoppedAcknowledged {

					t.Fatalf("outcome=%+v err=%v", outcome, err)
				}

			} else if err == nil ||
				outcome.StoppedAcknowledged {

				t.Fatalf("outcome=%+v err=%v", outcome, err)
			}
		})
	}
}

func TestElasticExecutionControlMonitorFailure(
	t *testing.T,
) {

	job := elasticControlledTestJob(true)

	var mu sync.Mutex
	polls := 0
	failed := false
	stopped := false

	hooks := elasticControlledExecutionHooks{

		control: func(
			ctx context.Context,
			request protocol.ElasticControlRequest,
		) (protocol.ElasticControlResponse, error) {

			mu.Lock()

			defer mu.Unlock()

			switch request.Action {

			case protocol.ElasticControlPoll:

				polls++

				if polls > 1 {

					return protocol.ElasticControlResponse{},
						errors.New("control channel disconnected")
				}

			case protocol.ElasticControlFailed:

				failed = true

				return elasticControlledTestResponse(
					true, false, false,
				), nil

			case protocol.ElasticControlStopped:

				stopped = true

				return elasticControlledTestResponse(
					true, false, false,
				), nil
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

				return protocol.InferenceResult{},
					true, err
			}

			<-ctx.Done()

			return protocol.InferenceResult{},
				true,
				context.Cause(ctx)
		},
	}

	parent, cancel := context.WithTimeout(
		context.Background(),
		3*time.Second,
	)

	defer cancel()

	outcome, err := runElasticControlledExecution(
		parent,
		job,
		hooks,
		time.Millisecond,
	)

	if !errors.Is(err, errElasticControlLost) ||
		!failed ||
		!stopped ||
		!outcome.LocalClean ||
		!outcome.StoppedAcknowledged {

		t.Fatalf(
			"outcome=%+v err=%v",
			outcome, err,
		)
	}
}
