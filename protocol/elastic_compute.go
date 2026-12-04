package protocol

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

const ElasticComputeProtocolVersion = 2

const (
	ElasticComputeModeSingle      = "single"
	ElasticComputeModeLocal       = "local-multi-gpu"
	ElasticComputeModeDistributed = "distributed"
)

const (
	ElasticComputeRoleCoordinator = "coordinator"
	ElasticComputeRoleParticipant = "participant"
)

// Limits are supplied by the trusted admission policy.
// They are not structural limits of the wire protocol.
type ElasticComputeLimits struct {
	MaxDevices int
	MaxWorkers int
}

// DeviceID identifies the runtime-visible GPU.
//
// ResourceID identifies the physical resource inside
// its Worker. Both identities must be resolved against
// trusted Worker telemetry before admission.
type ElasticGPUAllocation struct {
	WorkerID   string `json:"worker_id"`
	DeviceID   string `json:"device_id"`
	ResourceID string `json:"resource_id"`

	Backend   string `json:"backend"`
	RuntimeID string `json:"runtime_id"`

	TotalBytes    uint64 `json:"total_bytes"`
	FreeBytes     uint64 `json:"free_bytes"`
	RequiredBytes uint64 `json:"required_bytes"`

	// Assigned model weight bytes, not total VRAM.
	WeightBytes uint64 `json:"weight_bytes"`
}

// The Coordinator is a Worker, not a particular GPU.
//
// Allocation order is part of the plan and must be
// preserved by the execution backend.
type ElasticComputePlan struct {
	Version int `json:"version"`

	CoordinatorID string `json:"coordinator_id"`

	ModelID         string `json:"model_id"`
	CatalogSequence uint64 `json:"catalog_sequence"`

	ModelWeightBytes uint64 `json:"model_weight_bytes"`
	ContextTokens    int    `json:"context_tokens"`

	Allocations []ElasticGPUAllocation `json:"allocations"`
}

type ElasticComputeWorkerGroup struct {
	WorkerID string `json:"worker_id"`
	Role     string `json:"role"`

	AllocationIndexes []int `json:"allocation_indexes"`

	RequiredBytes uint64 `json:"required_bytes"`
	WeightBytes   uint64 `json:"weight_bytes"`
}

type elasticPhysicalIdentity struct {
	WorkerID   string
	ResourceID string
}

type elasticDeviceIdentity struct {
	WorkerID string
	DeviceID string
}

func validElasticIdentifier(value string) bool {

	if len(value) == 0 ||
		len(value) > 256 ||
		!utf8.ValidString(value) ||
		strings.TrimSpace(value) != value {

		return false
	}

	for _, ch := range value {

		if unicode.IsControl(ch) ||
			unicode.IsSpace(ch) {

			return false
		}
	}

	return true
}

func elasticCheckedAdd(
	a, b uint64,
) (uint64, bool) {

	if b > math.MaxUint64-a {
		return 0, false
	}

	return a + b, true
}

// ValidateElasticComputePlan validates the structure
// and internal accounting of an allocation plan.
//
// It does not authorize execution or prove that a
// runtime can implement the requested placement.
func ValidateElasticComputePlan(
	plan *ElasticComputePlan,
	limits ElasticComputeLimits,
) error {

	if plan == nil {
		return fmt.Errorf("missing elastic compute plan")
	}

	if plan.Version != ElasticComputeProtocolVersion {
		return fmt.Errorf("unsupported elastic protocol version")
	}

	if limits.MaxDevices <= 0 ||
		limits.MaxWorkers <= 0 {

		return fmt.Errorf("invalid elastic admission limits")
	}

	if len(plan.Allocations) == 0 ||
		len(plan.Allocations) > limits.MaxDevices {

		return fmt.Errorf("elastic device limit exceeded")
	}

	if !ValidDistributedInferenceNodeID(
		plan.CoordinatorID,
	) {
		return fmt.Errorf("invalid elastic coordinator")
	}

	if !validElasticIdentifier(plan.ModelID) ||
		len(plan.ModelID) > 128 ||
		plan.CatalogSequence == 0 ||
		plan.ModelWeightBytes == 0 ||
		plan.ContextTokens <= 0 ||
		plan.ContextTokens > 1048576 {

		return fmt.Errorf("invalid elastic model identity")
	}

	workers := make(map[string]struct{})

	resources := make(
		map[elasticPhysicalIdentity]struct{},
	)

	devices := make(
		map[elasticDeviceIdentity]struct{},
	)

	var totalWeights uint64
	var totalRequired uint64

	coordinatorFound := false

	for index, allocation := range plan.Allocations {

		if !ValidDistributedInferenceNodeID(
			allocation.WorkerID,
		) {
			return fmt.Errorf(
				"allocation %d: invalid Worker identity",
				index,
			)
		}

		if !validElasticIdentifier(
			allocation.DeviceID,
		) ||
			!ValidGPUResourceID(
				allocation.ResourceID,
			) ||
			!validElasticIdentifier(
				allocation.Backend,
			) ||
			!validElasticIdentifier(
				allocation.RuntimeID,
			) {

			return fmt.Errorf(
				"allocation %d: invalid GPU or runtime identity",
				index,
			)
		}

		if allocation.TotalBytes == 0 ||
			allocation.FreeBytes > allocation.TotalBytes ||
			allocation.RequiredBytes == 0 ||
			allocation.RequiredBytes > allocation.FreeBytes ||
			allocation.WeightBytes == 0 ||
			allocation.WeightBytes > allocation.RequiredBytes {

			return fmt.Errorf(
				"allocation %d: invalid GPU memory allocation",
				index,
			)
		}

		physical := elasticPhysicalIdentity{
			WorkerID: allocation.WorkerID,

			ResourceID: strings.ToLower(
				allocation.ResourceID,
			),
		}

		if _, exists := resources[physical]; exists {

			return fmt.Errorf(
				"allocation %d: duplicate physical GPU",
				index,
			)
		}

		resources[physical] = struct{}{}

		device := elasticDeviceIdentity{
			WorkerID: allocation.WorkerID,

			DeviceID: strings.ToLower(
				allocation.DeviceID,
			),
		}

		if _, exists := devices[device]; exists {

			return fmt.Errorf(
				"allocation %d: duplicate runtime device",
				index,
			)
		}

		devices[device] = struct{}{}

		workers[allocation.WorkerID] = struct{}{}

		if len(workers) > limits.MaxWorkers {

			return fmt.Errorf(
				"elastic Worker limit exceeded",
			)
		}

		if allocation.WorkerID == plan.CoordinatorID {
			coordinatorFound = true
		}

		var valid bool

		totalWeights, valid = elasticCheckedAdd(
			totalWeights,
			allocation.WeightBytes,
		)

		if !valid {
			return fmt.Errorf("elastic weight accounting overflow")
		}

		totalRequired, valid = elasticCheckedAdd(
			totalRequired,
			allocation.RequiredBytes,
		)

		if !valid {
			return fmt.Errorf("elastic memory accounting overflow")
		}
	}

	if !coordinatorFound {
		return fmt.Errorf("coordinator has no GPU allocation")
	}

	if totalWeights != plan.ModelWeightBytes {
		return fmt.Errorf("elastic model weight accounting mismatch")
	}

	if totalRequired < totalWeights {
		return fmt.Errorf("invalid total elastic memory")
	}

	return nil
}

// ElasticComputeWorkerGroups derives Worker roles
// without assuming one Worker per GPU.
//
// The Coordinator is returned first. Participant
// order follows the first allocation of each Worker.
func ElasticComputeWorkerGroups(
	plan *ElasticComputePlan,
	limits ElasticComputeLimits,
) ([]ElasticComputeWorkerGroup, error) {

	if err := ValidateElasticComputePlan(
		plan, limits,
	); err != nil {

		return nil, err
	}

	groups := []ElasticComputeWorkerGroup{
		{
			WorkerID: plan.CoordinatorID,
			Role:     ElasticComputeRoleCoordinator,
		},
	}

	indexes := map[string]int{
		plan.CoordinatorID: 0,
	}

	for index, allocation := range plan.Allocations {

		groupIndex, exists :=
			indexes[allocation.WorkerID]

		if !exists {

			groupIndex = len(groups)

			indexes[allocation.WorkerID] =
				groupIndex

			groups = append(
				groups,
				ElasticComputeWorkerGroup{
					WorkerID: allocation.WorkerID,
					Role:     ElasticComputeRoleParticipant,
				},
			)
		}

		group := &groups[groupIndex]

		group.AllocationIndexes = append(
			group.AllocationIndexes,
			index,
		)

		group.RequiredBytes +=
			allocation.RequiredBytes

		group.WeightBytes +=
			allocation.WeightBytes
	}

	return groups, nil
}

func ElasticComputeExecutionMode(
	plan *ElasticComputePlan,
	limits ElasticComputeLimits,
) (string, error) {

	groups, err := ElasticComputeWorkerGroups(
		plan, limits,
	)

	if err != nil {
		return "", err
	}

	if len(plan.Allocations) == 1 {
		return ElasticComputeModeSingle, nil
	}

	if len(groups) == 1 {
		return ElasticComputeModeLocal, nil
	}

	return ElasticComputeModeDistributed, nil
}
