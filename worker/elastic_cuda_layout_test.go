package main

import (
	"ai-cluster/protocol"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const elasticCUDATestGiB uint64 = 1024 * 1024 * 1024

func elasticCUDATestPlan(
	workers ...int,
) (
	*protocol.ElasticComputePlan,
	protocol.ElasticComputeLimits,
) {

	plan := &protocol.ElasticComputePlan{

		Version: protocol.ElasticComputeProtocolVersion,

		CoordinatorID: fmt.Sprintf("%032x", 1),

		ModelID: "elastic-cuda-test",

		CatalogSequence: 1,

		ContextTokens: 4096,
	}

	for index, worker := range workers {

		weights := uint64(
			index%3+1,
		) * elasticCUDATestGiB

		plan.ModelWeightBytes += weights

		plan.Allocations = append(

			plan.Allocations,

			protocol.ElasticGPUAllocation{

				WorkerID: fmt.Sprintf(
					"%032x", worker,
				),

				DeviceID: fmt.Sprintf(
					"GPU-00000000-0000-0000-0000-%012x",
					index+1,
				),

				ResourceID: fmt.Sprintf(
					"pci/0000:%02x:%02x.%x",
					(index/256)%256,
					(index/8)%32,
					index%8,
				),

				Backend: "CUDA",

				RuntimeID: "elastic-cuda-test-runtime",

				TotalBytes: 16 * elasticCUDATestGiB,

				FreeBytes: 14 * elasticCUDATestGiB,

				RequiredBytes: weights + elasticCUDATestGiB,

				WeightBytes: weights,
			},
		)
	}

	limits := protocol.ElasticComputeLimits{

		MaxDevices: len(workers),

		MaxWorkers: len(workers),
	}

	return plan, limits
}

func TestElasticCUDAExecutionModes(
	t *testing.T,
) {

	cases := []struct {
		name string

		workers []int

		locals int

		remotes int
	}{

		{"single", []int{1}, 1, 0},

		{"local-multi-gpu", []int{1, 1, 1, 1}, 4, 0},

		{"two-workers", []int{1, 2}, 1, 1},

		{"five-workers", []int{1, 2, 3, 4, 5}, 1, 4},

		{"mixed-topology", []int{1, 1, 2, 3, 3}, 2, 3},
	}

	for _, tc := range cases {

		t.Run(tc.name, func(t *testing.T) {

			plan, limits := elasticCUDATestPlan(
				tc.workers...,
			)

			layout, err :=
				buildElasticCUDAExecutionLayout(
					plan, limits,
				)

			if err != nil {
				t.Fatal(err)
			}

			if len(layout.Local) != tc.locals ||
				len(layout.Remote) != tc.remotes ||
				len(layout.Ordered) != len(tc.workers) {

				t.Fatal(
					"incorrect elastic CUDA topology",
				)
			}

			endpoints := make(map[int]string)

			for index, remote := range layout.Remote {

				endpoints[remote.AllocationIndex] =
					fmt.Sprintf(
						"127.0.0.1:%d",
						30000+index,
					)
			}

			inputs, err :=
				buildElasticCUDAExecutionInputs(
					plan, limits, endpoints,
				)

			if err != nil {
				t.Fatal(err)
			}

			if tc.remotes == 0 &&
				inputs.RPCArgument != "" {

				t.Fatal(
					"local inference unexpectedly requires RPC",
				)
			}

			if tc.remotes > 0 {

				count := len(strings.Split(
					inputs.RPCArgument, ",",
				))

				if count != tc.remotes {

					t.Fatal(
						"incorrect RPC endpoint count",
					)
				}
			}

			t.Logf(
				"local=%d remote=%d rpc=%s split=%s",
				tc.locals,
				tc.remotes,
				inputs.RPCArgument,
				inputs.PlannedTensorSplit,
			)
		})
	}
}

func TestElasticCUDAExecutionOrdering(
	t *testing.T,
) {

	plan, limits := elasticCUDATestPlan(
		1, 1, 2, 3, 3,
	)

	// The endpoint map is intentionally not
	// ordered by Worker or allocation.
	endpoints := map[int]string{

		4: "127.0.0.1:31004",

		2: "127.0.0.1:31002",

		3: "127.0.0.1:31003",
	}

	inputs, err :=
		buildElasticCUDAExecutionInputs(
			plan, limits, endpoints,
		)

	if err != nil {
		t.Fatal(err)
	}

	expectedRPC :=
		"127.0.0.1:31002," +
			"127.0.0.1:31003," +
			"127.0.0.1:31004"

	if inputs.RPCArgument != expectedRPC {

		t.Fatal(
			"RPC endpoint ordering mismatch",
		)
	}

	expectedUUIDs := strings.Join(
		[]string{

			plan.Allocations[0].DeviceID,

			plan.Allocations[1].DeviceID,
		}, ",",
	)

	if inputs.CUDAVisibleDevices !=
		expectedUUIDs {

		t.Fatal(
			"local GPU ordering mismatch",
		)
	}

	expectedSplit :=
		"1073741824,2147483648,3221225472," +
			"1073741824,2147483648"

	if inputs.PlannedTensorSplit !=
		expectedSplit {

		t.Fatal(
			"weight ratio ordering mismatch",
		)
	}

	if !reflect.DeepEqual(

		inputs.ExpectedAllocationOrder,

		[]int{0, 1, 2, 3, 4},
	) {

		t.Fatal(
			"allocation indexes were reordered",
		)
	}
}

func TestElasticCUDAExecutionRejectInvalidDevices(
	t *testing.T,
) {

	cases := map[string]func(*protocol.ElasticComputePlan){

		"unsupported-backend": func(
			p *protocol.ElasticComputePlan,
		) {

			p.Allocations[2].Backend =
				"Vulkan"
		},

		"duplicate-cuda-uuid": func(
			p *protocol.ElasticComputePlan,
		) {

			p.Allocations[2].DeviceID =
				p.Allocations[0].DeviceID
		},

		"invalid-cuda-uuid": func(
			p *protocol.ElasticComputePlan,
		) {

			p.Allocations[0].DeviceID =
				"CUDA0"
		},

		"inconsistent-worker-runtime": func(
			p *protocol.ElasticComputePlan,
		) {

			p.Allocations[1].RuntimeID =
				"unexpected-runtime"
		},
	}

	for name, mutate := range cases {

		t.Run(name, func(t *testing.T) {

			plan, limits := elasticCUDATestPlan(
				1, 1, 2, 3,
			)

			mutate(plan)

			if _, err :=
				buildElasticCUDAExecutionLayout(
					plan, limits,
				); err == nil {

				t.Fatal(
					"invalid CUDA execution layout accepted",
				)
			}
		})
	}
}

func TestElasticCUDAExecutionRejectEndpoints(
	t *testing.T,
) {

	cases := map[string]map[int]string{

		"missing-endpoint": {

			1: "127.0.0.1:31001",
		},

		"duplicate-endpoint": {

			1: "127.0.0.1:31001",

			2: "127.0.0.1:31001",
		},

		"local-allocation-endpoint": {

			0: "127.0.0.1:31000",

			2: "127.0.0.1:31002",
		},

		"unknown-allocation": {

			1: "127.0.0.1:31001",

			99: "127.0.0.1:31002",
		},

		"external-address": {

			1: "100.64.0.2:50052",

			2: "127.0.0.1:31002",
		},

		"wildcard-address": {

			1: "0.0.0.0:50052",

			2: "127.0.0.1:31002",
		},

		"dns-address": {

			1: "localhost:50052",

			2: "127.0.0.1:31002",
		},

		"invalid-port": {

			1: "127.0.0.1:0",

			2: "127.0.0.1:31002",
		},

		"endpoint-injection": {

			1: "127.0.0.1:31001,127.0.0.1:31003",

			2: "127.0.0.1:31002",
		},
	}

	for name, endpoints := range cases {

		t.Run(name, func(t *testing.T) {

			plan, limits := elasticCUDATestPlan(
				1, 2, 3,
			)

			if _, err :=
				buildElasticCUDAExecutionInputs(
					plan,
					limits,
					endpoints,
				); err == nil {

				t.Fatal(
					"invalid RPC endpoint map accepted",
				)
			}
		})
	}
}

func TestElasticCUDAExecutionRejectReordering(
	t *testing.T,
) {

	plan, limits := elasticCUDATestPlan(
		1, 2, 1, 3,
	)

	// Generic layout remains valid. The initial
	// CUDA adapter must not silently reinterpret
	// an interleaved authorized placement.
	if _, err :=
		buildElasticCUDAExecutionLayout(
			plan, limits,
		); err != nil {

		t.Fatal(err)
	}

	endpoints := map[int]string{

		1: "127.0.0.1:31001",

		3: "127.0.0.1:31003",
	}

	if _, err :=
		buildElasticCUDAExecutionInputs(
			plan, limits, endpoints,
		); err == nil {

		t.Fatal(
			"interleaved placement silently reordered",
		)
	}
}

func TestElasticCUDAExecutionLargeTopology(
	t *testing.T,
) {

	const devices = 64

	workers := make([]int, devices)

	for index := range workers {

		workers[index] = index/4 + 1
	}

	plan, limits := elasticCUDATestPlan(
		workers...,
	)

	endpoints := make(map[int]string)

	for index := 4; index < devices; index++ {

		endpoints[index] = fmt.Sprintf(
			"127.0.0.1:%d", 32000+index,
		)
	}

	inputs, err :=
		buildElasticCUDAExecutionInputs(
			plan, limits, endpoints,
		)

	if err != nil {
		t.Fatal(err)
	}

	if len(strings.Split(
		inputs.CUDAVisibleDevices, ",",
	)) != 4 {

		t.Fatal(
			"incorrect local device count",
		)
	}

	if len(strings.Split(
		inputs.RPCArgument, ",",
	)) != 60 {

		t.Fatal(
			"incorrect remote device count",
		)
	}

	if len(strings.Split(
		inputs.PlannedTensorSplit, ",",
	)) != devices {

		t.Fatal(
			"incorrect tensor split count",
		)
	}
}
