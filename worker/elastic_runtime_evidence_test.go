package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"strings"
	"testing"
)

func elasticEvidenceFixture(t *testing.T, workers ...int) (*protocol.ElasticComputePlan, *elasticCUDAExecutionInputs, []elasticCoordinatorDevice, string, string) {
	t.Helper()
	plan, limits := elasticCUDATestPlan(workers...)
	// equal weights, to make the independent test fixture predictable
	plan.ModelWeightBytes = 0
	for i := range plan.Allocations {
		a := &plan.Allocations[i]
		a.WeightBytes = 1024 * elasticEvidenceMiB
		a.RequiredBytes = 2048 * elasticEvidenceMiB
		plan.ModelWeightBytes += a.WeightBytes
	}
	endpoints := map[int]string{}
	for i, a := range plan.Allocations {
		if a.WorkerID != plan.CoordinatorID {
			endpoints[i] = fmt.Sprintf("127.0.0.1:%d", 31000+i)
		}
	}
	inputs, err := buildElasticCUDAExecutionInputs(plan, limits, endpoints)
	if err != nil {
		t.Fatal(err)
	}
	var inventory, logs strings.Builder
	inventory.WriteString("ggml_cuda_init: CUDA initialized\nAvailable devices:\n")
	devices := make([]elasticCoordinatorDevice, 0, len(workers))
	local, remote := 0, 0
	for i, a := range plan.Allocations {
		name, desc, key := "", "", ""
		if a.WorkerID == plan.CoordinatorID {
			name = fmt.Sprintf("CUDA%d", local)
			local++
			desc = "NVIDIA GeForce (test)"
			key = name
		} else {
			name = fmt.Sprintf("RPC%d", remote)
			remote++
			desc = endpoints[i]
			key = "RPC0[" + desc + "]"
		}
		devices = append(devices, elasticCoordinatorDevice{AllocationIndex: i, Name: name, Endpoint: endpoints[i]})
		fmt.Fprintf(&inventory, "  %s: %s (%d MiB, %d MiB free)\n", name, desc, a.TotalBytes/elasticEvidenceMiB, a.FreeBytes/elasticEvidenceMiB)
		fmt.Fprintf(&logs, "llama_prepare_model_devices: using device %s (%s) (unknown id) - 14000 MiB free\n", name, desc)
		fmt.Fprintf(&logs, "load_tensors: %s model buffer size = 800.00 MiB\nllama_context: %s compute buffer size = 80.00 MiB\n", key, key)
		if i%2 == 0 {
			fmt.Fprintf(&logs, "llama_kv_cache: %s KV buffer size = 60.00 MiB\n", key)
		} else {
			fmt.Fprintf(&logs, "llama_memory_recurrent: %s RS buffer size = 40.00 MiB\n", key)
		}
		fmt.Fprintf(&logs, "llama_kv_cache: %s rotation buffer size = 1.00 MiB\n", key)
		for j := 0; j < 3; j++ {
			fmt.Fprintf(&logs, "load_tensors: layer %3d assigned to device %s, is_swa = 0\n", i*3+j, name)
		}
	}
	fmt.Fprintf(&logs, "load_tensors: offloaded %d/%d layers to GPU\nllama_context: backend_ptrs.size() = %d\n", 3*len(workers), 3*len(workers), len(workers)+1)
	logs.WriteString("load_tensors: CPU_Mapped model buffer size = 90.00 MiB\nllama_context: CUDA_Host output buffer size = 1.00 MiB\n")
	return plan, inputs, devices, inventory.String(), logs.String()
}

func TestElasticRuntimeEvidenceInventory(t *testing.T) {
	for _, workers := range [][]int{{1}, {1, 1}, {1, 1, 2, 3, 3}, {1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}} {
		p, in, devices, inventory, logs := elasticEvidenceFixture(t, workers...)
		actual, err := parseElasticPinnedInventory(p, in, inventory)
		if err != nil {
			t.Fatal(err)
		}
		for i, d := range actual {
			if d != devices[i] {
				t.Fatalf("incorrect mapping %v", d)
			}
		}
		if err := validateElasticPinnedPlacement(context.Background(), p, actual, logs); err != nil {
			t.Fatalf("topology %v: %v", workers, err)
		}
	}
}

func TestElasticRuntimeEvidenceRejectInventory(t *testing.T) {
	p, in, _, inventory, _ := elasticEvidenceFixture(t, 1, 2, 2)
	for name, raw := range map[string]string{
		"missing":         strings.Replace(inventory, "  RPC1: 127.0.0.1:31002 (16384 MiB, 14336 MiB free)\n", "", 1),
		"same endpoint":   strings.Replace(inventory, "127.0.0.1:31002", "127.0.0.1:31001", 1),
		"wrong endpoint":  strings.Replace(inventory, "127.0.0.1:31002", "127.0.0.1:31999", 1),
		"wrong total":     strings.Replace(inventory, "16384 MiB", "16383 MiB", 1),
		"low free":        strings.Replace(inventory, "14336 MiB free", "2047 MiB free", 1),
		"duplicate name":  strings.Replace(inventory, "RPC1:", "RPC0:", 1),
		"unknown backend": inventory + "  Vulkan0: Other GPU (8192 MiB, 4096 MiB free)\n",
		"truncated":       strings.TrimSuffix(inventory, " MiB free)\n"),
	} {
		t.Run(name, func(t *testing.T) {
			if raw == inventory {
				t.Fatal("test mutation failed")
			}
			if _, err := parseElasticPinnedInventory(p, in, raw); err == nil {
				t.Fatal("invalid inventory accepted")
			}
		})
	}
	// Enumeration order need not equal authorized allocation order.
	lines := strings.Split(inventory, "\n")
	lines[3], lines[4] = lines[4], lines[3]
	if _, err := parseElasticPinnedInventory(p, in, strings.Join(lines, "\n")); err != nil {
		t.Fatal(err)
	}
}

func TestElasticRuntimeEvidenceRejectPlacement(t *testing.T) {
	p, _, devices, _, logs := elasticEvidenceFixture(t, 1, 2, 2)
	for name, raw := range map[string]string{
		"wrong layer":                   strings.Replace(logs, "layer   0 assigned to device CUDA0", "layer   0 assigned to device RPC0", 1),
		"wrong endpoint":                strings.Replace(logs, "RPC0[127.0.0.1:31002]", "RPC0[127.0.0.1:31999]", 1),
		"global ordinal used in buffer": strings.Replace(logs, "RPC0[127.0.0.1:31002]", "RPC1[127.0.0.1:31002]", 1),
		"memory exceeded":               strings.Replace(logs, "800.00 MiB", "2500.00 MiB", 1),
		"cumulative memory exceeded":    logs + "load_tensors: CUDA0 model buffer size = 1500.00 MiB\n",
		"zero compute":                  strings.Replace(logs, "80.00 MiB", "0.00 MiB", 1),
		"missing model":                 strings.Replace(logs, "load_tensors: CUDA0 model buffer size = 800.00 MiB\n", "", 1),
		"CPU RS":                        logs + "llama_memory_recurrent: CPU RS buffer size = 10.00 MiB\n",
		"duplicate layer":               logs + "load_tensors: layer 0 assigned to device CUDA0, is_swa = 0\n",
		"partial offload":               strings.Replace(logs, "9/9 layers", "8/9 layers", 1),
		"backend limit":                 strings.Replace(logs, "backend_ptrs.size() = 4", "backend_ptrs.size() = 17", 1),
		"wrong startup mapping":         strings.Replace(logs, "using device RPC1 (127.0.0.1:31002)", "using device RPC1 (127.0.0.1:31001)", 1),
		"unknown buffer kind":           logs + "llama_context: CUDA0 mystery buffer size = 10.00 MiB\n",
		"fallback":                      logs + "tensor cannot be used with preferred buffer type\n",
	} {
		t.Run(name, func(t *testing.T) {
			if raw == logs {
				t.Fatal("test mutation failed")
			}
			if err := validateElasticPinnedPlacement(context.Background(), p, devices, raw); err == nil {
				t.Fatal("invalid placement accepted")
			}
		})
	}
}

func TestElasticRuntimeEvidenceLimitsAndRounding(t *testing.T) {
	workers := make([]int, 16)
	for i := range workers {
		workers[i] = i + 1
	}
	p, inputs, _, raw, _ := elasticEvidenceFixture(t, workers...)
	if _, err := parseElasticPinnedInventory(p, inputs, raw); err == nil {
		t.Fatal("runtime ceiling bypassed")
	}
	p, _, _, _, _ = elasticEvidenceFixture(t, 1, 2, 3)
	p.Allocations[0].WeightBytes = 1000
	p.Allocations[1].WeightBytes = 2000
	p.Allocations[2].WeightBytes = 1000
	p.ModelWeightBytes = 4000
	actual, err := elasticPinnedExpectedLayers(p, 8)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{0, 0, 1, 1, 1, 1, 2, 2} {
		if actual[i] != want {
			t.Fatal(actual)
		}
	}
	p.Allocations[1].WeightBytes = 1
	p.Allocations[0].WeightBytes = 1002
	p.ModelWeightBytes = 2003
	if _, err := elasticPinnedExpectedLayers(p, 8); err == nil {
		t.Fatal("unused GPU accepted")
	}
	if n, err := elasticRoundedBufferBytes("1.00"); err != nil || n != 1053819 {
		t.Fatalf("rounded bytes=%d err=%v", n, err)
	}
}
