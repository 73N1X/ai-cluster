package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// The index identifies an allocation in the original
// authorized plan, not a CUDA or Vulkan device ordinal.
type ElasticIndexedAllocation struct {
	AllocationIndex int                  `json:"allocation_index"`
	Allocation      ElasticGPUAllocation `json:"allocation"`
}

// Each remote GPU has an independent credential.
//
// Never include credentials in telemetry, diagnostic
// messages or public job-status responses.
type ElasticRPCBinding struct {
	AllocationIndex int    `json:"allocation_index"`
	Token           string `json:"token"`
}

type ElasticWorkerAssignment struct {
	Version int `json:"version"`

	Role string `json:"role"`

	CoordinatorID string `json:"coordinator_id"`

	PlanSHA256 string `json:"plan_sha256"`

	DeviceCount int `json:"device_count"`

	ContextTokens int `json:"context_tokens"`

	// Only the coordinator receives the complete plan.
	Plan *ElasticComputePlan `json:"plan,omitempty"`

	// Participants receive only their own allocations.
	Local []ElasticIndexedAllocation `json:"local,omitempty"`

	// Coordinator: every remote binding.
	// Participant: only bindings for its assigned GPUs.
	RPCBindings []ElasticRPCBinding `json:"rpc_bindings,omitempty"`
}

func SupportsElasticComputeV2(
	capabilities *WorkerCapabilities,
) bool {

	return capabilities != nil &&
		capabilities.ElasticComputeVersion ==
			ElasticComputeProtocolVersion
}

func ElasticComputePlanSHA256(
	plan *ElasticComputePlan,
) (string, error) {

	if plan == nil {
		return "", fmt.Errorf("missing elastic plan")
	}

	payload, err := json.Marshal(plan)

	if err != nil {
		return "", err
	}

	digest := sha256.Sum256(payload)

	return hex.EncodeToString(digest[:]), nil
}

// BuildElasticWorkerAssignments is called by a trusted
// admission path after the plan and token set have been
// authorized.
//
// The supplied tokens must be generated independently
// with a cryptographically secure random generator.
//
// No credentials are created from Worker-controlled data.
func BuildElasticWorkerAssignments(
	plan *ElasticComputePlan,
	limits ElasticComputeLimits,
	tokens map[int]string,
) (map[string]*ElasticWorkerAssignment, error) {

	groups, err := ElasticComputeWorkerGroups(
		plan, limits,
	)

	if err != nil {
		return nil, err
	}

	digest, err := ElasticComputePlanSHA256(plan)

	if err != nil {
		return nil, err
	}

	// Own the coordinator's plan snapshot so that
	// callers cannot mutate it through the input slice.
	snapshot := *plan

	snapshot.Allocations = append(
		[]ElasticGPUAllocation(nil),
		plan.Allocations...,
	)

	assignments := make(
		map[string]*ElasticWorkerAssignment,
		len(groups),
	)

	for _, group := range groups {

		assignment := &ElasticWorkerAssignment{
			Version:       ElasticComputeProtocolVersion,
			Role:          group.Role,
			CoordinatorID: plan.CoordinatorID,
			PlanSHA256:    digest,
			DeviceCount:   len(plan.Allocations),
			ContextTokens: plan.ContextTokens,
		}

		if group.WorkerID == plan.CoordinatorID {
			assignment.Plan = &snapshot
		}

		assignments[group.WorkerID] = assignment
	}

	coordinator := assignments[plan.CoordinatorID]

	seenTokens := make(map[string]struct{})

	workerRuntimes := make(map[string]string)

	remoteCount := 0

	for index, allocation := range plan.Allocations {

		// Initial execution uses one runtime
		// installation per Worker.
		if previous, exists :=
			workerRuntimes[allocation.WorkerID]; exists && previous != allocation.RuntimeID {

			return nil, fmt.Errorf(
				"inconsistent elastic Worker runtime",
			)
		}

		workerRuntimes[allocation.WorkerID] =
			allocation.RuntimeID

		token, exists := tokens[index]

		if allocation.WorkerID == plan.CoordinatorID {

			if exists {

				return nil, fmt.Errorf(
					"unexpected token for local GPU",
				)
			}

			continue
		}

		remoteCount++

		if !exists ||
			!ValidDistributedInferenceToken(token) {

			return nil, fmt.Errorf(
				"missing or invalid elastic RPC credential",
			)
		}

		if _, exists := seenTokens[token]; exists {

			return nil, fmt.Errorf(
				"duplicate elastic RPC credential",
			)
		}

		seenTokens[token] = struct{}{}

		binding := ElasticRPCBinding{
			AllocationIndex: index,
			Token:           token,
		}

		coordinator.RPCBindings = append(
			coordinator.RPCBindings,
			binding,
		)

		participant := assignments[allocation.WorkerID]

		participant.Local = append(
			participant.Local,
			ElasticIndexedAllocation{
				AllocationIndex: index,
				Allocation:      allocation,
			},
		)

		participant.RPCBindings = append(
			participant.RPCBindings,
			binding,
		)
	}

	if len(tokens) != remoteCount {

		return nil, fmt.Errorf(
			"unexpected elastic RPC token indexes",
		)
	}

	return assignments, nil
}

func validateElasticRPCBindings(
	bindings []ElasticRPCBinding,
	expected []int,
) error {

	if len(bindings) != len(expected) {

		return fmt.Errorf(
			"elastic RPC binding count mismatch",
		)
	}

	seen := make(map[string]struct{})

	for index, binding := range bindings {

		if binding.AllocationIndex != expected[index] ||
			!ValidDistributedInferenceToken(binding.Token) {

			return fmt.Errorf(
				"invalid elastic RPC binding",
			)
		}

		if _, exists := seen[binding.Token]; exists {

			return fmt.Errorf(
				"duplicate elastic RPC binding",
			)
		}

		seen[binding.Token] = struct{}{}
	}

	return nil
}

// Structural validation of an authenticated assignment.
//
// This does not replace runtime authorization,
// signed catalog verification, physical GPU discovery,
// admission or transport authentication.
func ValidateElasticWorkerAssignment(
	job *Job,
	nodeID string,
	limits ElasticComputeLimits,
	now time.Time,
) error {

	if job == nil ||
		job.Elastic == nil ||
		job.Distributed != nil ||
		job.GPUResourceID != "" ||
		job.WorkerID != nodeID ||
		!ValidDistributedInferenceNodeID(nodeID) ||
		!ValidDistributedInferenceToken(job.ID) ||
		job.Status != JobDispatched {

		return fmt.Errorf("invalid elastic job identity")
	}

	assignment := job.Elastic

	if assignment.Version != ElasticComputeProtocolVersion ||
		!ValidDistributedInferenceNodeID(
			assignment.CoordinatorID,
		) ||
		!ValidDistributedInferenceToken(
			assignment.PlanSHA256,
		) ||
		job.TargetNodeID != assignment.CoordinatorID ||
		limits.MaxDevices <= 0 ||
		limits.MaxWorkers <= 0 ||
		assignment.DeviceCount <= 0 ||
		assignment.DeviceCount > limits.MaxDevices ||
		assignment.ContextTokens <= 0 ||
		assignment.ContextTokens > 1048576 ||
		!validElasticIdentifier(job.ModelID) ||
		!validElasticIdentifier(job.RuntimeID) ||
		job.CatalogSequence == 0 {

		return fmt.Errorf(
			"invalid elastic assignment metadata",
		)
	}

	lifetime := job.ExpiresAt.Sub(job.CreatedAt)

	if job.CreatedAt.IsZero() ||
		lifetime <= 0 ||
		lifetime > DistributedInferenceJobLifetime ||
		now.Before(job.CreatedAt.Add(-time.Minute)) ||
		!now.Before(job.ExpiresAt) {

		return fmt.Errorf("invalid elastic job lifetime")
	}

	switch job.Type {

	case JobElasticInference:

		if assignment.Role != ElasticComputeRoleCoordinator ||
			nodeID != assignment.CoordinatorID ||
			assignment.Plan == nil ||
			len(assignment.Local) != 0 ||
			job.Inference == nil {

			return fmt.Errorf(
				"invalid elastic coordinator assignment",
			)
		}

		plan := assignment.Plan

		if err := ValidateElasticComputePlan(
			plan, limits,
		); err != nil {

			return err
		}

		if plan.CoordinatorID != nodeID ||
			plan.ModelID != job.ModelID ||
			plan.CatalogSequence != job.CatalogSequence ||
			plan.ContextTokens != assignment.ContextTokens ||
			plan.ContextTokens != job.Inference.ContextTokens ||
			len(plan.Allocations) != assignment.DeviceCount {

			return fmt.Errorf(
				"elastic coordinator plan mismatch",
			)
		}

		digest, err := ElasticComputePlanSHA256(plan)

		if err != nil {
			return err
		}

		if digest != assignment.PlanSHA256 {

			return fmt.Errorf(
				"elastic plan digest mismatch",
			)
		}

		// Keep the current experimental inference
		// restrictions until streaming and tools
		// receive dedicated elastic implementations.
		if err := ValidateDistributedChatRequest(
			job.Inference,
			len(job.Inference.Messages) != 0,
		); err != nil {

			return err
		}

		expected := make([]int, 0)

		runtimes := make(map[string]string)

		for index, allocation := range plan.Allocations {

			if previous, exists :=
				runtimes[allocation.WorkerID]; exists &&
				previous != allocation.RuntimeID {

				return fmt.Errorf(
					"inconsistent elastic Worker runtime",
				)
			}

			runtimes[allocation.WorkerID] =
				allocation.RuntimeID

			if allocation.WorkerID == nodeID {

				if allocation.RuntimeID != job.RuntimeID {

					return fmt.Errorf(
						"elastic coordinator runtime mismatch",
					)
				}

			} else {

				expected = append(expected, index)
			}
		}

		return validateElasticRPCBindings(
			assignment.RPCBindings,
			expected,
		)

	case JobElasticRPCParticipant:

		if assignment.Role != ElasticComputeRoleParticipant ||
			nodeID == assignment.CoordinatorID ||
			assignment.Plan != nil ||
			job.Inference != nil ||
			len(assignment.Local) == 0 ||
			len(assignment.Local) >= assignment.DeviceCount {

			return fmt.Errorf(
				"invalid elastic participant assignment",
			)
		}

		// Reuse the common GPU identity and memory
		// validators on the participant's local subset.
		//
		// This is a local validation projection,
		// not a replacement for the global plan.
		localPlan := ElasticComputePlan{
			Version:         ElasticComputeProtocolVersion,
			CoordinatorID:   nodeID,
			ModelID:         job.ModelID,
			CatalogSequence: job.CatalogSequence,
			ContextTokens:   assignment.ContextTokens,
		}

		expected := make(
			[]int, 0, len(assignment.Local),
		)

		previous := -1

		for _, local := range assignment.Local {

			allocation := local.Allocation

			if local.AllocationIndex <= previous ||
				local.AllocationIndex >= assignment.DeviceCount ||
				allocation.WorkerID != nodeID ||
				allocation.RuntimeID != job.RuntimeID {

				return fmt.Errorf(
					"invalid local elastic allocation",
				)
			}

			previous = local.AllocationIndex

			weights, ok := elasticCheckedAdd(
				localPlan.ModelWeightBytes,
				allocation.WeightBytes,
			)

			if !ok {

				return fmt.Errorf(
					"elastic local weight accounting overflow",
				)
			}

			localPlan.ModelWeightBytes = weights

			localPlan.Allocations = append(
				localPlan.Allocations,
				allocation,
			)

			expected = append(
				expected,
				local.AllocationIndex,
			)
		}

		if err := ValidateElasticComputePlan(
			&localPlan, limits,
		); err != nil {

			return err
		}

		return validateElasticRPCBindings(
			assignment.RPCBindings,
			expected,
		)

	default:

		return fmt.Errorf("unsupported elastic job type")
	}
}
