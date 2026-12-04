package protocol

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"
)

func elasticAssignmentFixture(
	t *testing.T,
	devices int,
	perWorker int,
) (
	*ElasticComputePlan,
	ElasticComputeLimits,
	map[int]string,
) {

	t.Helper()

	plan := elasticTestPlan(
		t, devices, perWorker,
	)

	plan.ContextTokens = LegacyInferenceContext

	limits := ElasticComputeLimits{
		MaxDevices: devices,
		MaxWorkers: devices,
	}

	tokens := make(map[int]string)

	for index, allocation := range plan.Allocations {

		if allocation.WorkerID != plan.CoordinatorID {

			// Deterministic test fixture only.
			tokens[index] = fmt.Sprintf(
				"%064x", index+1,
			)
		}
	}

	return plan, limits, tokens
}

func elasticAssignmentTestJob(
	t *testing.T,
	plan *ElasticComputePlan,
	workerID string,
	assignment *ElasticWorkerAssignment,
	now time.Time,
) *Job {

	t.Helper()

	job := &Job{
		ID:              fmt.Sprintf("%064x", 999999),
		Type:            JobElasticRPCParticipant,
		Status:          JobDispatched,
		WorkerID:        workerID,
		TargetNodeID:    plan.CoordinatorID,
		ModelID:         plan.ModelID,
		CatalogSequence: plan.CatalogSequence,
		CreatedAt:       now.Add(-time.Second),
		ExpiresAt:       now.Add(10 * time.Minute),
		Elastic:         assignment,
	}

	for _, allocation := range plan.Allocations {

		if allocation.WorkerID == workerID {

			job.RuntimeID = allocation.RuntimeID
			break
		}
	}

	if workerID == plan.CoordinatorID {

		job.Type = JobElasticInference

		job.Inference = &InferenceRequest{
			Prompt:        "Elastic assignment test",
			ContextTokens: plan.ContextTokens,
			MaxTokens:     LegacyInferenceTokens,
		}
	}

	return job
}

func TestElasticAssignmentScaling(t *testing.T) {

	cases := []struct {
		devices   int
		perWorker int
	}{
		{1, 1},
		{4, 4},
		{5, 1},
		{12, 4},
		{64, 4},
		{1024, 8},
		{1024, 1},
	}

	for _, tc := range cases {

		t.Run(
			fmt.Sprintf(
				"%d-GPUs-%d-per-Worker",
				tc.devices, tc.perWorker,
			),

			func(t *testing.T) {

				plan, limits, tokens :=
					elasticAssignmentFixture(
						t,
						tc.devices,
						tc.perWorker,
					)

				assignments, err :=
					BuildElasticWorkerAssignments(
						plan, limits, tokens,
					)

				if err != nil {
					t.Fatal(err)
				}

				expectedWorkers :=
					(tc.devices + tc.perWorker - 1) /
						tc.perWorker

				if len(assignments) != expectedWorkers {
					t.Fatal("incorrect Worker count")
				}

				now := time.Now()

				totalRemoteAllocations := 0
				totalPayloadBytes := 0

				for workerID, assignment := range assignments {

					job := elasticAssignmentTestJob(
						t, plan,
						workerID, assignment, now,
					)

					if err := ValidateElasticWorkerAssignment(
						job, workerID, limits, now,
					); err != nil {

						t.Fatalf(
							"Worker %s: %v",
							workerID, err,
						)
					}

					payload, err := json.Marshal(job)

					if err != nil {
						t.Fatal(err)
					}

					totalPayloadBytes += len(payload)

					if workerID != plan.CoordinatorID {

						if assignment.Plan != nil ||
							job.Inference != nil {

							t.Fatal(
								"participant received coordinator data",
							)
						}

						totalRemoteAllocations +=
							len(assignment.Local)

						for _, local := range assignment.Local {

							if local.Allocation.WorkerID !=
								workerID {

								t.Fatal(
									"foreign GPU disclosed",
								)
							}
						}
					}
				}

				if totalRemoteAllocations != len(tokens) {

					t.Fatal(
						"remote allocation projection mismatch",
					)
				}

				t.Logf(
					"devices=%d workers=%d remote=%d wire_bytes=%d",
					tc.devices,
					len(assignments),
					totalRemoteAllocations,
					totalPayloadBytes,
				)
			},
		)
	}
}

func TestElasticAssignmentCredentialIsolation(
	t *testing.T,
) {

	plan, limits, tokens :=
		elasticAssignmentFixture(t, 12, 4)

	assignments, err :=
		BuildElasticWorkerAssignments(
			plan, limits, tokens,
		)

	if err != nil {
		t.Fatal(err)
	}

	coordinator :=
		assignments[plan.CoordinatorID]

	if len(coordinator.RPCBindings) != 8 {
		t.Fatal("incorrect coordinator RPC binding count")
	}

	seen := make(map[string]bool)

	for workerID, assignment := range assignments {

		if workerID == plan.CoordinatorID {
			continue
		}

		if len(assignment.Local) != 4 ||
			len(assignment.RPCBindings) != 4 {

			t.Fatal(
				"incorrect participant credential scope",
			)
		}

		for index, binding := range assignment.RPCBindings {

			local := assignment.Local[index]

			if binding.AllocationIndex !=
				local.AllocationIndex ||
				binding.Token !=
					tokens[local.AllocationIndex] ||
				seen[binding.Token] {

				t.Fatal("RPC credential isolation failure")
			}

			seen[binding.Token] = true
		}
	}

	if len(seen) != len(tokens) {
		t.Fatal("missing isolated credentials")
	}
}

func TestElasticAssignmentRejectBadCredentials(
	t *testing.T,
) {

	cases := map[string]func(map[int]string){

		"missing": func(tokens map[int]string) {
			delete(tokens, 2)
		},

		"duplicate": func(tokens map[int]string) {
			tokens[2] = tokens[1]
		},

		"local": func(tokens map[int]string) {
			tokens[0] = fmt.Sprintf("%064x", 99)
		},

		"foreign-index": func(tokens map[int]string) {
			tokens[99] = fmt.Sprintf("%064x", 99)
		},

		"malformed": func(tokens map[int]string) {
			tokens[1] = "invalid"
		},
	}

	for name, mutate := range cases {

		t.Run(name, func(t *testing.T) {

			plan, limits, tokens :=
				elasticAssignmentFixture(t, 4, 1)

			mutate(tokens)

			if _, err := BuildElasticWorkerAssignments(
				plan, limits, tokens,
			); err == nil {

				t.Fatal("invalid RPC credentials accepted")
			}
		})
	}
}

func TestElasticAssignmentRejectInvalidJobs(
	t *testing.T,
) {

	cases := []struct {
		name        string
		coordinator bool
		mutate      func(*Job)
	}{
		{
			"wrong-role", false,
			func(j *Job) {
				j.Elastic.Role =
					ElasticComputeRoleCoordinator
			},
		},
		{
			"wrong-target", false,
			func(j *Job) {
				j.TargetNodeID = j.WorkerID
			},
		},
		{
			"foreign-allocation", false,
			func(j *Job) {
				j.Elastic.Local[0].Allocation.WorkerID =
					j.Elastic.CoordinatorID
			},
		},
		{
			"foreign-index", false,
			func(j *Job) {
				j.Elastic.Local[0].AllocationIndex =
					j.Elastic.DeviceCount
			},
		},
		{
			"wrong-binding-index", false,
			func(j *Job) {
				j.Elastic.RPCBindings[0].AllocationIndex++
			},
		},
		{
			"participant-prompt", false,
			func(j *Job) {
				j.Inference = &InferenceRequest{}
			},
		},
		{
			"wrong-runtime", false,
			func(j *Job) {
				j.RuntimeID = "unexpected-runtime"
			},
		},
		{
			"wrong-version", true,
			func(j *Job) {
				j.Elastic.Version++
			},
		},
		{
			"plan-digest-mismatch", true,
			func(j *Job) {
				j.Elastic.Plan.Allocations[0].FreeBytes--
			},
		},
		{
			"streaming", true,
			func(j *Job) {
				j.Inference.Stream = true
			},
		},
		{
			"wrong-context", true,
			func(j *Job) {
				j.Elastic.ContextTokens++
			},
		},
		{
			"expired", true,
			func(j *Job) {
				j.ExpiresAt = j.CreatedAt
			},
		},
		{
			"not-dispatched", false,
			func(j *Job) {
				j.Status = JobQueued
			},
		},
		{
			"mixed-legacy-assignment", true,
			func(j *Job) {
				j.Distributed =
					&DistributedInferenceAssignment{}
			},
		},
	}

	for _, tc := range cases {

		t.Run(tc.name, func(t *testing.T) {

			plan, limits, tokens :=
				elasticAssignmentFixture(t, 6, 2)

			assignments, err :=
				BuildElasticWorkerAssignments(
					plan, limits, tokens,
				)

			if err != nil {
				t.Fatal(err)
			}

			workerID := plan.CoordinatorID

			if !tc.coordinator {
				workerID = plan.Allocations[2].WorkerID
			}

			now := time.Now()

			job := elasticAssignmentTestJob(
				t, plan, workerID,
				assignments[workerID], now,
			)

			// Confirm the original fixture is valid
			// before testing the specific mutation.
			if err := ValidateElasticWorkerAssignment(
				job, workerID, limits, now,
			); err != nil {

				t.Fatalf(
					"invalid baseline fixture: %v",
					err,
				)
			}

			tc.mutate(job)

			if err := ValidateElasticWorkerAssignment(
				job, workerID, limits, now,
			); err == nil {

				t.Fatal("invalid elastic job accepted")
			}
		})
	}
}

func TestElasticAssignmentJSONRoundTrip(t *testing.T) {

	plan, limits, tokens :=
		elasticAssignmentFixture(t, 12, 3)

	assignments, err :=
		BuildElasticWorkerAssignments(
			plan, limits, tokens,
		)

	if err != nil {
		t.Fatal(err)
	}

	for workerID, assignment := range assignments {

		payload, err := json.Marshal(assignment)

		if err != nil {
			t.Fatal(err)
		}

		var decoded ElasticWorkerAssignment

		if err := json.Unmarshal(
			payload, &decoded,
		); err != nil {

			t.Fatal(err)
		}

		if !reflect.DeepEqual(assignment, &decoded) {

			t.Fatal(
				"elastic assignment serialization mismatch",
			)
		}

		now := time.Now()

		job := elasticAssignmentTestJob(
			t, plan, workerID, &decoded, now,
		)

		if err := ValidateElasticWorkerAssignment(
			job, workerID, limits, now,
		); err != nil {

			t.Fatal(err)
		}
	}
}

func TestElasticAssignmentPlanSnapshot(t *testing.T) {

	plan, limits, tokens :=
		elasticAssignmentFixture(t, 4, 2)

	assignments, err :=
		BuildElasticWorkerAssignments(
			plan, limits, tokens,
		)

	if err != nil {
		t.Fatal(err)
	}

	coordinator :=
		assignments[plan.CoordinatorID]

	original :=
		coordinator.Plan.Allocations[0].DeviceID

	plan.Allocations[0].DeviceID = "modified-device"

	if coordinator.Plan.Allocations[0].DeviceID != original {

		t.Fatal("authorized plan snapshot mutated")
	}
}

func TestElasticAssignmentCapabilityNegotiation(
	t *testing.T,
) {

	for _, capabilities := range []*WorkerCapabilities{
		nil,
		{},
		{ProtocolVersion: 1},
		{ElasticComputeVersion: 1},
		{ElasticComputeVersion: 3},
	} {

		if SupportsElasticComputeV2(capabilities) {

			t.Fatal(
				"unsupported Worker capability accepted",
			)
		}
	}

	if !SupportsElasticComputeV2(
		&WorkerCapabilities{
			ProtocolVersion:       1,
			ElasticComputeVersion: ElasticComputeProtocolVersion,
		},
	) {

		t.Fatal("valid elastic capability rejected")
	}

	// Legacy Worker capabilities omit the new
	// field, retaining their existing wire format.
	payload, err := json.Marshal(
		WorkerCapabilities{},
	)

	if err != nil {
		t.Fatal(err)
	}

	var decoded map[string]any

	if err := json.Unmarshal(
		payload, &decoded,
	); err != nil {

		t.Fatal(err)
	}

	if _, exists :=
		decoded["elastic_compute_version"]; exists {

		t.Fatal(
			"legacy capabilities unexpectedly advertise elastic support",
		)
	}
}
