package protocol

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"testing"
)

const elasticTestGiB uint64 = 1024 * 1024 * 1024

// Reuse the existing canonical resource identity
// format instead of introducing another GPU namespace.
func elasticTestResourceID(
	t *testing.T,
	index int,
) string {

	t.Helper()

	candidate := fmt.Sprintf(
		"pci/0000:%02x:%02x.%x",
		(index/256)%256,
		(index/8)%32,
		index%8,
	)

	if !ValidGPUResourceID(candidate) {

		t.Fatalf(
			"invalid canonical PCI fixture: %q",
			candidate,
		)
	}

	return candidate
}

func elasticTestPlan(
	t *testing.T,
	devices int,
	devicesPerWorker int,
) *ElasticComputePlan {

	t.Helper()

	plan := &ElasticComputePlan{
		Version: ElasticComputeProtocolVersion,

		CoordinatorID: fmt.Sprintf("%032x", 1),

		ModelID:         "elastic-test-model",
		CatalogSequence: 1,

		ModelWeightBytes: uint64(devices) * elasticTestGiB,

		ContextTokens: 4096,
	}

	for index := 0; index < devices; index++ {

		workerID := fmt.Sprintf(
			"%032x",
			index/devicesPerWorker+1,
		)

		allocation := ElasticGPUAllocation{
			WorkerID: workerID,

			DeviceID: fmt.Sprintf(
				"device-%d", index,
			),

			ResourceID: elasticTestResourceID(
				t, index,
			),

			Backend:   "CUDA",
			RuntimeID: "elastic-test-runtime",

			TotalBytes:    16 * elasticTestGiB,
			FreeBytes:     14 * elasticTestGiB,
			RequiredBytes: 2 * elasticTestGiB,
			WeightBytes:   elasticTestGiB,
		}

		plan.Allocations = append(
			plan.Allocations,
			allocation,
		)
	}

	return plan
}

func TestElasticComputeScaling(t *testing.T) {

	for _, count := range []int{
		1, 2, 3, 5, 8, 16, 64, 256, 1024,
	} {

		t.Run(fmt.Sprintf("%d-GPUs", count),
			func(t *testing.T) {

				plan := elasticTestPlan(
					t, count, 1,
				)

				limits := ElasticComputeLimits{
					MaxDevices: count,
					MaxWorkers: count,
				}

				groups, err :=
					ElasticComputeWorkerGroups(
						plan, limits,
					)

				if err != nil {
					t.Fatal(err)
				}

				if len(groups) != count {
					t.Fatal("incorrect Worker count")
				}

				if groups[0].Role !=
					ElasticComputeRoleCoordinator {

					t.Fatal("missing coordinator")
				}

				for _, group := range groups[1:] {

					if group.Role !=
						ElasticComputeRoleParticipant {

						t.Fatal("invalid participant role")
					}
				}
			},
		)
	}
}

func TestElasticComputeExecutionModes(t *testing.T) {

	cases := []struct {
		devices   int
		perWorker int
		mode      string
	}{
		{1, 1, ElasticComputeModeSingle},
		{4, 4, ElasticComputeModeLocal},
		{4, 2, ElasticComputeModeDistributed},
		{9, 3, ElasticComputeModeDistributed},
	}

	limits := ElasticComputeLimits{
		MaxDevices: 16,
		MaxWorkers: 16,
	}

	for _, tc := range cases {

		plan := elasticTestPlan(
			t, tc.devices, tc.perWorker,
		)

		mode, err := ElasticComputeExecutionMode(
			plan, limits,
		)

		if err != nil || mode != tc.mode {

			t.Fatalf(
				"mode=%s expected=%s err=%v",
				mode, tc.mode, err,
			)
		}
	}
}

func TestElasticComputeMultipleGPUsPerWorker(t *testing.T) {

	plan := elasticTestPlan(t, 12, 4)

	groups, err := ElasticComputeWorkerGroups(
		plan,
		ElasticComputeLimits{
			MaxDevices: 12,
			MaxWorkers: 3,
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if len(groups) != 3 {
		t.Fatal("expected three Workers")
	}

	for _, group := range groups {

		if len(group.AllocationIndexes) != 4 {
			t.Fatal("expected four GPUs per Worker")
		}

		if group.RequiredBytes != 8*elasticTestGiB {
			t.Fatal("incorrect group memory accounting")
		}

		if group.WeightBytes != 4*elasticTestGiB {
			t.Fatal("incorrect group weight accounting")
		}
	}
}

func TestElasticComputeRejectInvalidPlans(t *testing.T) {

	cases := map[string]func(*ElasticComputePlan){

		"wrong-version": func(p *ElasticComputePlan) {
			p.Version++
		},

		"missing-coordinator": func(p *ElasticComputePlan) {
			p.CoordinatorID = fmt.Sprintf("%032x", 999)
		},

		"duplicate-physical-gpu": func(p *ElasticComputePlan) {
			p.Allocations[1].ResourceID =
				p.Allocations[0].ResourceID
		},

		"duplicate-runtime-device": func(p *ElasticComputePlan) {
			p.Allocations[1].DeviceID =
				p.Allocations[0].DeviceID
		},

		"insufficient-memory": func(p *ElasticComputePlan) {
			p.Allocations[0].FreeBytes = 1
		},

		"impossible-free-memory": func(p *ElasticComputePlan) {
			p.Allocations[0].FreeBytes =
				p.Allocations[0].TotalBytes + 1
		},

		"missing-runtime": func(p *ElasticComputePlan) {
			p.Allocations[0].RuntimeID = ""
		},

		"weight-accounting-mismatch": func(p *ElasticComputePlan) {
			p.ModelWeightBytes++
		},

		"zero-weight-allocation": func(p *ElasticComputePlan) {
			p.Allocations[0].WeightBytes = 0
		},

		"no-allocations": func(p *ElasticComputePlan) {
			p.Allocations = nil
		},

		"memory-overflow": func(p *ElasticComputePlan) {

			p.Allocations[0].TotalBytes = math.MaxUint64
			p.Allocations[0].FreeBytes = math.MaxUint64
			p.Allocations[0].RequiredBytes = math.MaxUint64
		},
	}

	for name, mutate := range cases {

		t.Run(name, func(t *testing.T) {

			plan := elasticTestPlan(t, 4, 2)

			mutate(plan)

			if ValidateElasticComputePlan(
				plan,
				ElasticComputeLimits{
					MaxDevices: 4,
					MaxWorkers: 2,
				},
			) == nil {

				t.Fatal("invalid plan accepted")
			}
		})
	}
}

func TestElasticComputeOperationalLimits(t *testing.T) {

	plan := elasticTestPlan(t, 8, 2)

	cases := []ElasticComputeLimits{
		{MaxDevices: 7, MaxWorkers: 4},
		{MaxDevices: 8, MaxWorkers: 3},
		{MaxDevices: 0, MaxWorkers: 4},
		{MaxDevices: 8, MaxWorkers: 0},
	}

	for _, limits := range cases {

		if ValidateElasticComputePlan(
			plan, limits,
		) == nil {

			t.Fatal("operational limit not enforced")
		}
	}

	if err := ValidateElasticComputePlan(
		plan,
		ElasticComputeLimits{
			MaxDevices: 8,
			MaxWorkers: 4,
		},
	); err != nil {

		t.Fatal(err)
	}
}

func TestElasticComputeJSONRoundTrip(t *testing.T) {

	original := elasticTestPlan(t, 12, 3)

	encoded, err := json.Marshal(original)

	if err != nil {
		t.Fatal(err)
	}

	var decoded ElasticComputePlan

	if err := json.Unmarshal(
		encoded, &decoded,
	); err != nil {

		t.Fatal(err)
	}

	if !reflect.DeepEqual(original, &decoded) {
		t.Fatal("elastic protocol serialization mismatch")
	}

	if err := ValidateElasticComputePlan(
		&decoded,
		ElasticComputeLimits{
			MaxDevices: 12,
			MaxWorkers: 4,
		},
	); err != nil {

		t.Fatal(err)
	}
}

func TestElasticComputeBackendExtensibility(t *testing.T) {

	plan := elasticTestPlan(t, 4, 2)

	plan.Allocations[0].Backend = "CUDA"
	plan.Allocations[1].Backend = "Vulkan"
	plan.Allocations[2].Backend = "ROCm"
	plan.Allocations[3].Backend = "SYCL"

	// Structural acceptance does not imply that
	// these backends can execute together.
	if err := ValidateElasticComputePlan(
		plan,
		ElasticComputeLimits{
			MaxDevices: 4,
			MaxWorkers: 2,
		},
	); err != nil {

		t.Fatal(err)
	}
}

func BenchmarkElasticComputeValidation1024(
	b *testing.B,
) {

	plan := &ElasticComputePlan{
		Version:          ElasticComputeProtocolVersion,
		CoordinatorID:    fmt.Sprintf("%032x", 1),
		ModelID:          "elastic-benchmark",
		CatalogSequence:  1,
		ContextTokens:    4096,
		ModelWeightBytes: 1024 * elasticTestGiB,
	}

	for index := 0; index < 1024; index++ {

		resourceID := fmt.Sprintf(
			"pci/0000:%02x:%02x.%x",
			(index/256)%256,
			(index/8)%32,
			index%8,
		)

		if !ValidGPUResourceID(resourceID) {
			b.Fatalf("invalid canonical PCI fixture: %q", resourceID)
		}

		plan.Allocations = append(
			plan.Allocations,
			ElasticGPUAllocation{
				WorkerID:      fmt.Sprintf("%032x", index+1),
				DeviceID:      fmt.Sprintf("device-%d", index),
				ResourceID:    resourceID,
				Backend:       "CUDA",
				RuntimeID:     "benchmark-runtime",
				TotalBytes:    16 * elasticTestGiB,
				FreeBytes:     14 * elasticTestGiB,
				RequiredBytes: 2 * elasticTestGiB,
				WeightBytes:   elasticTestGiB,
			},
		)
	}

	limits := ElasticComputeLimits{
		MaxDevices: 1024,
		MaxWorkers: 1024,
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {

		if err := ValidateElasticComputePlan(
			plan, limits,
		); err != nil {

			b.Fatal(err)
		}
	}
}

func TestElasticComputeWorkerScopedPCI(t *testing.T) {

	plan := elasticTestPlan(t, 2, 1)

	// Different computers can legitimately have GPUs
	// at exactly the same PCI bus/device/function.
	plan.Allocations[1].ResourceID =
		plan.Allocations[0].ResourceID

	// Runtime-visible device names can also repeat
	// on different Workers.
	plan.Allocations[1].DeviceID =
		plan.Allocations[0].DeviceID

	limits := ElasticComputeLimits{
		MaxDevices: 2,
		MaxWorkers: 2,
	}

	if err := ValidateElasticComputePlan(
		plan, limits,
	); err != nil {

		t.Fatalf(
			"independent Workers rejected: %v",
			err,
		)
	}

	// The same physical device cannot be assigned
	// twice inside a single Worker.
	plan.Allocations[1].WorkerID =
		plan.Allocations[0].WorkerID

	if err := ValidateElasticComputePlan(
		plan, limits,
	); err == nil {

		t.Fatal("duplicate physical GPU accepted")
	}
}

func TestElasticComputeCoordinatorGroupOrder(t *testing.T) {

	plan := elasticTestPlan(t, 6, 2)

	// The Coordinator does not need to own
	// the first allocation in the ordered plan.
	plan.CoordinatorID =
		plan.Allocations[4].WorkerID

	groups, err := ElasticComputeWorkerGroups(
		plan,
		ElasticComputeLimits{
			MaxDevices: 6,
			MaxWorkers: 3,
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if len(groups) != 3 {
		t.Fatal("incorrect group count")
	}

	if groups[0].WorkerID != plan.CoordinatorID ||
		groups[0].Role != ElasticComputeRoleCoordinator {

		t.Fatal("Coordinator must be returned first")
	}

	expected := []int{4, 5}

	if !reflect.DeepEqual(
		groups[0].AllocationIndexes,
		expected,
	) {

		t.Fatal("allocation ordering was not preserved")
	}
}

func TestElasticComputeLargeMixedTopology(t *testing.T) {

	const count = 1024
	const devicesPerWorker = 8

	plan := elasticTestPlan(
		t, count, devicesPerWorker,
	)

	groups, err := ElasticComputeWorkerGroups(
		plan,
		ElasticComputeLimits{
			MaxDevices: count,
			MaxWorkers: count / devicesPerWorker,
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if len(groups) != count/devicesPerWorker {
		t.Fatal("incorrect large topology Worker count")
	}

	seen := make(map[int]bool)

	for _, group := range groups {

		if len(group.AllocationIndexes) != devicesPerWorker {
			t.Fatal("incorrect devices per Worker")
		}

		for _, index := range group.AllocationIndexes {

			if seen[index] {
				t.Fatal("duplicate allocation index")
			}

			seen[index] = true

			if plan.Allocations[index].WorkerID !=
				group.WorkerID {

				t.Fatal("allocation assigned to wrong Worker")
			}
		}
	}

	if len(seen) != count {
		t.Fatal("missing GPU allocations")
	}
}
