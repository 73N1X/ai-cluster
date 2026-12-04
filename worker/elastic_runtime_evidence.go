package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// These limits describe the audited b12674-ac1 adapter, not the cluster.
// CPU and any additional backends consume scheduler slots as well.
const elasticPinnedGPUCeiling = 15
const elasticPinnedBackendCeiling = 16
const elasticEvidenceMiB uint64 = 1024 * 1024

var elasticInventoryRow = regexp.MustCompile(`^\s*(\S+):\s+(.+)\s+\(([0-9]+) MiB, ([0-9]+) MiB free\)$`)
var elasticSelectedRow = regexp.MustCompile(`\busing device (\S+) \((.*)\) \(([^()]*)\) - ([0-9]+) MiB free\s*$`)
var elasticLayerRow = regexp.MustCompile(`\bload_tensors:\s+layer\s+([0-9]+)\s+assigned to device\s+([^,\s]+), is_swa = [01]\s*$`)
var elasticOffloadRow = regexp.MustCompile(`\boffloaded ([0-9]+)/([0-9]+) layers to GPU\s*$`)
var elasticBackendCountRow = regexp.MustCompile(`\bbackend_ptrs\.size\(\) = ([0-9]+)\s*$`)
var elasticBufferReport = regexp.MustCompile(`buffer size\s*=`)
var elasticBufferRow = regexp.MustCompile(`:\s+(\S+)\s+(model|KV|RS|compute|output|rotation|layer input|h_nextn) buffer size\s*=\s*([0-9]+\.[0-9]{2}) MiB(?: \([0-9]+ layers\))?\s*$`)

func elasticPinnedLayout(plan *protocol.ElasticComputePlan) (*elasticCUDAExecutionLayout, error) {
	return buildElasticCUDAExecutionLayout(plan, protocol.ElasticComputeLimits{MaxDevices: elasticPinnedGPUCeiling, MaxWorkers: elasticPinnedGPUCeiling})
}

// Parse the final inventory printed by common/arg.cpp. The local masked
// UUID/PCI check is a separate mandatory check by the coordinator.
func parseElasticPinnedInventory(plan *protocol.ElasticComputePlan, inputs *elasticCUDAExecutionInputs, text string) ([]elasticCoordinatorDevice, error) {
	layout, err := elasticPinnedLayout(plan)
	if err != nil {
		return nil, err
	}
	if inputs == nil {
		return nil, fmt.Errorf("missing elastic runtime inputs")
	}
	endpoints := map[int]string{}
	if len(layout.Remote) > 0 {
		parts := strings.Split(inputs.RPCArgument, ",")
		if len(parts) != len(layout.Remote) {
			return nil, fmt.Errorf("RPC inventory endpoint count mismatch")
		}
		for i, a := range layout.Remote {
			endpoints[a.AllocationIndex] = parts[i]
		}
	} else if inputs.RPCArgument != "" {
		return nil, fmt.Errorf("unexpected RPC inventory endpoints")
	}
	expected, err := buildElasticCUDAExecutionInputs(plan, protocol.ElasticComputeLimits{MaxDevices: elasticPinnedGPUCeiling, MaxWorkers: elasticPinnedGPUCeiling}, endpoints)
	if err != nil {
		return nil, err
	}
	if inputs.CUDAVisibleDevices != expected.CUDAVisibleDevices || inputs.PlannedTensorSplit != expected.PlannedTensorSplit || len(inputs.ExpectedAllocationOrder) != len(expected.ExpectedAllocationOrder) {
		return nil, fmt.Errorf("elastic runtime inputs differ from plan")
	}
	for i, index := range expected.ExpectedAllocationOrder {
		if inputs.ExpectedAllocationOrder[i] != index {
			return nil, fmt.Errorf("elastic runtime input order mismatch")
		}
	}
	names := map[string]int{}
	remote := map[string]int{}
	for i, a := range layout.Local {
		names[fmt.Sprintf("CUDA%d", i)] = a.AllocationIndex
	}
	for i, endpoint := range endpoints {
		remote[endpoint] = i
	}
	devices := make([]elasticCoordinatorDevice, len(layout.Ordered))
	seen := map[string]bool{}
	present := map[int]bool{}
	header := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "Available devices:" {
			if header {
				return nil, fmt.Errorf("duplicate runtime inventory")
			}
			header = true
			continue
		}
		if !header || line == "" {
			continue
		}
		m := elasticInventoryRow.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("unexpected runtime inventory row")
		}
		name, desc := m[1], m[2]
		index, ok := names[name]
		endpoint := ""
		if elasticCoordinatorRPCName.MatchString(name) {
			index, ok = remote[desc]
			endpoint = desc
		}
		if !ok || seen[name] || present[index] {
			return nil, fmt.Errorf("unexpected or duplicate runtime GPU")
		}
		total, e1 := strconv.ParseUint(m[3], 10, 64)
		free, e2 := strconv.ParseUint(m[4], 10, 64)
		a := plan.Allocations[index]
		if e1 != nil || e2 != nil || total != a.TotalBytes/elasticEvidenceMiB || free > total || free < a.RequiredBytes/elasticEvidenceMiB+boolToElasticUint(a.RequiredBytes%elasticEvidenceMiB != 0) {
			return nil, fmt.Errorf("runtime GPU capacity or free memory mismatch at allocation %d", index)
		}
		seen[name] = true
		present[index] = true
		devices[index] = elasticCoordinatorDevice{AllocationIndex: index, Name: name, Endpoint: endpoint}
	}
	if !header || len(present) != len(devices) {
		return nil, fmt.Errorf("incomplete runtime GPU inventory")
	}
	if _, err := elasticCoordinatorDeviceList(layout, endpoints, devices); err != nil {
		return nil, err
	}
	return devices, nil
}

func boolToElasticUint(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}

// Match std::stof plus cumulative float32 normalization in load_tensors.
// 'total' includes the output layer, but not the CPU input embedding layer.
func elasticPinnedExpectedLayers(plan *protocol.ElasticComputePlan, total int) ([]int, error) {
	if total <= 0 || total > 999 || len(plan.Allocations) > total {
		return nil, fmt.Errorf("unsupported elastic layer count")
	}
	splits := make([]float32, len(plan.Allocations))
	var sum float32
	for i, a := range plan.Allocations {
		sum += float32(a.WeightBytes)
		splits[i] = sum
	}
	if sum <= 0 || math.IsInf(float64(sum), 0) {
		return nil, fmt.Errorf("invalid split weight")
	}
	for i := range splits {
		splits[i] /= sum
	}
	result := make([]int, total)
	counts := make([]int, len(splits))
	for i := range result {
		fraction := float32(i) / float32(total)
		index := sort.Search(len(splits), func(j int) bool { return splits[j] > fraction })
		if index == len(splits) {
			return nil, fmt.Errorf("invalid split boundary")
		}
		result[i] = index
		counts[index]++
	}
	for _, count := range counts {
		if count == 0 {
			return nil, fmt.Errorf("allocation would receive no layers")
		}
	}
	return result, nil
}

type elasticPinnedBufferEvidence struct{ Model, KV, RS, Compute, Other uint64 }

func elasticEvidenceAdd(a, b uint64) (uint64, error) {
	if b > math.MaxUint64-a {
		return 0, fmt.Errorf("buffer accounting overflow")
	}
	return a + b, nil
}

// Logs use %.2f MiB; account for the upper rounding edge (+0.005 MiB).
// Even a printed 0.00 MiB may represent a small nonzero allocation.
func elasticRoundedBufferBytes(value string) (uint64, error) {
	parts := strings.Split(value, ".")
	if len(parts) != 2 || len(parts[1]) != 2 {
		return 0, fmt.Errorf("invalid buffer size format")
	}
	whole, e1 := strconv.ParseUint(parts[0], 10, 64)
	frac, e2 := strconv.ParseUint(parts[1], 10, 64)
	if e1 != nil || e2 != nil || whole > 16*1024*1024 || frac > 99 {
		return 0, fmt.Errorf("invalid buffer size")
	}
	// Use integer arithmetic to round upward without floating point loss.
	units := (whole*100+frac)*2 + 1
	return (units*elasticEvidenceMiB + 199) / 200, nil
}

// This is startup log evidence, not an exact allocator census. Unknown
// formats fail closed; hidden allocator costs need separate telemetry.
func validateElasticPinnedPlacement(ctx context.Context, plan *protocol.ElasticComputePlan, devices []elasticCoordinatorDevice, text string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	layout, err := elasticPinnedLayout(plan)
	if err != nil {
		return err
	}
	endpoints := map[int]string{}
	for _, d := range devices {
		if d.Endpoint != "" {
			endpoints[d.AllocationIndex] = d.Endpoint
		}
	}
	if _, err := elasticCoordinatorDeviceList(layout, endpoints, devices); err != nil {
		return err
	}
	if err := validateShardedOffload(text); err != nil {
		return err
	}
	names := map[string]int{}
	buffers := map[string]int{}
	for i, d := range devices {
		names[d.Name] = i
		key := d.Name
		if d.Endpoint != "" {
			key = "RPC0[" + d.Endpoint + "]"
		}
		buffers[key] = i
	}
	total := 0
	selected := 0
	backends := 0
	layers := map[int]int{}
	evidence := make([]elasticPinnedBufferEvidence, len(devices))
	cacheSeen := false
	modelSeen := make([]bool, len(devices))
	computeSeen := make([]bool, len(devices))
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "using device ") {
			m := elasticSelectedRow.FindStringSubmatch(line)
			if m == nil || selected >= len(devices) {
				return fmt.Errorf("unexpected startup device evidence")
			}
			d := devices[selected]
			if m[1] != d.Name || (d.Endpoint != "" && m[2] != d.Endpoint) {
				return fmt.Errorf("startup runtime identity or order changed")
			}
			selected++
		}
		if strings.Contains(line, "backend_ptrs.size() = ") {
			m := elasticBackendCountRow.FindStringSubmatch(line)
			if m == nil || backends != 0 {
				return fmt.Errorf("ambiguous backend count")
			}
			backends, err = strconv.Atoi(m[1])
			if err != nil || backends < len(devices)+1 || backends > elasticPinnedBackendCeiling {
				return fmt.Errorf("invalid scheduler backend count")
			}
		}
		if strings.Contains(line, " layers to GPU") && strings.Contains(line, "offloaded ") {
			m := elasticOffloadRow.FindStringSubmatch(line)
			if m == nil || total != 0 || m[1] != m[2] {
				return fmt.Errorf("incomplete or duplicate offload report")
			}
			total, err = strconv.Atoi(m[2])
			if err != nil || total <= 0 || total > 999 {
				return fmt.Errorf("unsupported offload count")
			}
		}
		if strings.Contains(line, "load_tensors:") && strings.Contains(line, "assigned to device") {
			m := elasticLayerRow.FindStringSubmatch(line)
			if m == nil {
				return fmt.Errorf("malformed layer assignment")
			}
			layer, e := strconv.Atoi(m[1])
			index, ok := names[m[2]]
			_, dup := layers[layer]
			if e != nil || layer < 0 || layer >= 999 || !ok || dup {
				return fmt.Errorf("unexpected or duplicate layer allocation")
			}
			layers[layer] = index
		}
		if elasticBufferReport.MatchString(line) {
			m := elasticBufferRow.FindStringSubmatch(line)
			if m == nil {
				return fmt.Errorf("unrecognized startup buffer report")
			}
			key, kind := m[1], m[2]
			size, e := elasticRoundedBufferBytes(m[3])
			if e != nil {
				return e
			}
			index, ok := buffers[key]
			if !ok {
				// CPU input embeddings and host staging/output are not GPU VRAM.
				// CPU/host KV or recurrent state is not authorized in this adapter.
				if key != "CPU" && key != "CPU_Mapped" && key != "CUDA_Host" {
					return fmt.Errorf("unknown runtime buffer identity")
				}
				if kind == "KV" || kind == "RS" || kind == "rotation" || kind == "layer input" || kind == "h_nextn" {
					return fmt.Errorf("unexpected host model state buffer")
				}
				continue
			}
			b := &evidence[index]
			var field *uint64
			positive := m[3] != "0.00"
			switch kind {
			case "model":
				field = &b.Model
				modelSeen[index] = modelSeen[index] || positive
			case "KV":
				field = &b.KV
				cacheSeen = cacheSeen || positive
			case "RS":
				field = &b.RS
				cacheSeen = cacheSeen || positive
			case "compute":
				field = &b.Compute
				computeSeen[index] = computeSeen[index] || positive
			default:
				field = &b.Other
			}
			*field, err = elasticEvidenceAdd(*field, size)
			if err != nil {
				return err
			}
		}
	}
	if selected != len(devices) || backends == 0 || total == 0 || len(layers) != total || !cacheSeen {
		return fmt.Errorf("incomplete elastic startup evidence")
	}
	expected, err := elasticPinnedExpectedLayers(plan, total)
	if err != nil {
		return err
	}
	for i, index := range expected {
		actual, ok := layers[i]
		if !ok || actual != index {
			return fmt.Errorf("elastic layer placement mismatch at layer %d", i)
		}
	}
	for i, b := range evidence {
		if !modelSeen[i] || !computeSeen[i] {
			return fmt.Errorf("missing model or compute buffer at allocation %d", i)
		}
		var bytes uint64
		for _, part := range []uint64{b.Model, b.KV, b.RS, b.Compute, b.Other} {
			bytes, err = elasticEvidenceAdd(bytes, part)
			if err != nil {
				return err
			}
		}
		if bytes > plan.Allocations[i].RequiredBytes {
			return fmt.Errorf("reported GPU buffers exceed reservation at allocation %d", i)
		}
	}
	return ctx.Err()
}
