package main

import (
	"ai-cluster/protocol"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// Each allocation represents one physical GPU.
//
// AllocationIndex refers to the original authorized
// elastic plan. Never infer physical identity from
// a CUDA ordinal alone.
type elasticCUDAAllocation struct {
	AllocationIndex int

	WorkerID string

	GPUUUID string

	ResourceID string

	RuntimeID string

	RequiredBytes uint64

	WeightBytes uint64
}

type elasticCUDAExecutionLayout struct {
	CoordinatorID string

	Local []elasticCUDAAllocation

	Remote []elasticCUDAAllocation

	Ordered []elasticCUDAAllocation
}

// Candidate runtime inputs.
//
// These values must not be used to launch inference
// until runtime device enumeration and placement
// have been independently verified.
type elasticCUDAExecutionInputs struct {
	CUDAVisibleDevices string

	RPCArgument string

	PlannedTensorSplit string

	ExpectedAllocationOrder []int
}

// This adapter deliberately supports CUDA only.
//
// The elastic protocol itself remains backend-agnostic.
// Actual runtime compatibility, signed catalog checks,
// telemetry and admission must be verified separately.
func buildElasticCUDAExecutionLayout(
	plan *protocol.ElasticComputePlan,
	limits protocol.ElasticComputeLimits,
) (*elasticCUDAExecutionLayout, error) {

	if err := protocol.ValidateElasticComputePlan(
		plan, limits,
	); err != nil {

		return nil, err
	}

	layout := &elasticCUDAExecutionLayout{

		CoordinatorID: plan.CoordinatorID,

		Ordered: make(
			[]elasticCUDAAllocation,
			0,
			len(plan.Allocations),
		),
	}

	seenUUIDs := make(map[string]struct{})

	workerRuntimes := make(map[string]string)

	for index, allocation := range plan.Allocations {

		if allocation.Backend != "CUDA" {

			return nil, fmt.Errorf(
				"allocation %d: unsupported elastic CUDA backend",
				index,
			)
		}

		if !protocol.ValidInferenceShardGPUUUID(
			allocation.DeviceID,
		) {

			return nil, fmt.Errorf(
				"allocation %d: invalid CUDA GPU UUID",
				index,
			)
		}

		// CUDA UUIDs identify physical devices.
		// Duplicate UUIDs across independent Workers
		// are treated as suspicious by this adapter.
		normalizedUUID := strings.ToLower(
			allocation.DeviceID,
		)

		if _, exists := seenUUIDs[normalizedUUID]; exists {

			return nil, fmt.Errorf(
				"allocation %d: duplicate CUDA GPU UUID",
				index,
			)
		}

		seenUUIDs[normalizedUUID] = struct{}{}

		// Initial CUDA execution uses a consistent
		// runtime installation within each Worker.
		if previous, exists :=
			workerRuntimes[allocation.WorkerID]; exists &&
			previous != allocation.RuntimeID {

			return nil, fmt.Errorf(
				"allocation %d: inconsistent Worker runtime",
				index,
			)
		}

		workerRuntimes[allocation.WorkerID] =
			allocation.RuntimeID

		device := elasticCUDAAllocation{

			AllocationIndex: index,

			WorkerID: allocation.WorkerID,

			GPUUUID: allocation.DeviceID,

			ResourceID: allocation.ResourceID,

			RuntimeID: allocation.RuntimeID,

			RequiredBytes: allocation.RequiredBytes,

			WeightBytes: allocation.WeightBytes,
		}

		layout.Ordered = append(
			layout.Ordered,
			device,
		)

		if allocation.WorkerID ==
			plan.CoordinatorID {

			layout.Local = append(
				layout.Local,
				device,
			)

		} else {

			layout.Remote = append(
				layout.Remote,
				device,
			)
		}
	}

	return layout, nil
}

// Only accept coordinator-local IPv4 loopback
// proxy addresses.
//
// RPC endpoint creation, authentication and ownership
// are responsibilities of the future transport layer.
// Address validation alone does not establish trust.
func validElasticLocalRPCEndpoint(
	endpoint string,
) bool {

	address, err := netip.ParseAddrPort(endpoint)

	if err != nil ||
		address.Port() == 0 ||
		address.String() != endpoint {

		return false
	}

	return address.Addr() ==
		netip.MustParseAddr("127.0.0.1")
}

// Translate the authorized plan into candidate
// runtime inputs.
//
// Each remote allocation requires its own local
// proxy endpoint. Endpoint map keys are allocation
// indexes, not Worker IDs.
//
// This prevents multiple GPUs on one Worker from
// collapsing into a single ambiguous RPC binding.
func buildElasticCUDAExecutionInputs(
	plan *protocol.ElasticComputePlan,
	limits protocol.ElasticComputeLimits,
	endpoints map[int]string,
) (*elasticCUDAExecutionInputs, error) {

	layout, err := buildElasticCUDAExecutionLayout(
		plan, limits,
	)

	if err != nil {
		return nil, err
	}

	if len(endpoints) != len(layout.Remote) {

		return nil, fmt.Errorf(
			"elastic RPC endpoint count mismatch",
		)
	}

	localUUIDs := make(
		[]string, 0, len(layout.Local),
	)

	remoteEndpoints := make(
		[]string, 0, len(layout.Remote),
	)

	weightParts := make(
		[]string, 0, len(layout.Ordered),
	)

	expectedOrder := make(
		[]int, 0, len(layout.Ordered),
	)

	seenEndpoints := make(map[string]struct{})

	remoteStarted := false

	// For the initial CUDA adapter, the authorized
	// plan must list local devices first, followed
	// by remote devices.
	//
	// Do not silently reorder a model placement plan.
	// The generic protocol supports arbitrary ordering,
	// but this adapter cannot assume runtime ordering.
	for _, device := range layout.Ordered {

		local := device.WorkerID ==
			layout.CoordinatorID

		if local {

			if remoteStarted {

				return nil, fmt.Errorf(
					"elastic CUDA plan requires local devices first",
				)
			}

			if _, exists :=
				endpoints[device.AllocationIndex]; exists {

				return nil, fmt.Errorf(
					"unexpected RPC endpoint for local GPU",
				)
			}

			localUUIDs = append(
				localUUIDs,
				device.GPUUUID,
			)

		} else {

			remoteStarted = true

			endpoint, exists :=
				endpoints[device.AllocationIndex]

			if !exists ||
				!validElasticLocalRPCEndpoint(
					endpoint,
				) {

				return nil, fmt.Errorf(
					"allocation %d: invalid local RPC proxy",
					device.AllocationIndex,
				)
			}

			if _, exists :=
				seenEndpoints[endpoint]; exists {

				return nil, fmt.Errorf(
					"duplicate elastic RPC endpoint",
				)
			}

			seenEndpoints[endpoint] = struct{}{}

			remoteEndpoints = append(
				remoteEndpoints,
				endpoint,
			)
		}

		// Preserve the authorized weight ratio.
		// This is a candidate split, not a verified
		// llama.cpp layer placement.
		weightParts = append(

			weightParts,

			strconv.FormatUint(
				device.WeightBytes, 10,
			),
		)

		expectedOrder = append(
			expectedOrder,
			device.AllocationIndex,
		)
	}

	return &elasticCUDAExecutionInputs{

		CUDAVisibleDevices: strings.Join(
			localUUIDs, ",",
		),

		RPCArgument: strings.Join(
			remoteEndpoints, ",",
		),

		PlannedTensorSplit: strings.Join(
			weightParts, ",",
		),

		ExpectedAllocationOrder: expectedOrder,
	}, nil
}
