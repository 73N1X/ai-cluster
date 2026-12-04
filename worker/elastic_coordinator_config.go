package main

import (
	"ai-cluster/protocol"
	"fmt"
	"regexp"
	"strings"
)

// Names must be resolved from the actual runtime inventory. RPC ordinal
// alone is not sufficient: the verifier must bind it to its local endpoint.
// This is an evidence contract, not an implementation of runtime discovery.
type elasticCoordinatorDevice struct {
	AllocationIndex int
	Name            string
	Endpoint        string
}

var elasticCoordinatorRPCName = regexp.MustCompile(`^RPC(0|[1-9][0-9]*)$`)

func elasticCoordinatorDeviceList(layout *elasticCUDAExecutionLayout, endpoints map[int]string, devices []elasticCoordinatorDevice) (string, error) {
	if layout == nil || len(devices) != len(layout.Ordered) || len(endpoints) != len(layout.Remote) {
		return "", fmt.Errorf("elastic runtime device count mismatch")
	}
	names := make([]string, 0, len(devices))
	seen := make(map[string]bool)
	localIndex := 0
	for i, a := range layout.Ordered {
		d := devices[i]
		if d.AllocationIndex != a.AllocationIndex || seen[d.Name] {
			return "", fmt.Errorf("elastic runtime device order or identity mismatch")
		}
		if a.WorkerID == layout.CoordinatorID {
			if d.Name != fmt.Sprintf("CUDA%d", localIndex) || d.Endpoint != "" {
				return "", fmt.Errorf("elastic local runtime identity mismatch")
			}
			localIndex++
		} else {
			endpoint, ok := endpoints[a.AllocationIndex]
			if !ok || !validElasticLocalRPCEndpoint(endpoint) || d.Endpoint != endpoint || !elasticCoordinatorRPCName.MatchString(d.Name) {
				return "", fmt.Errorf("elastic RPC runtime endpoint mismatch")
			}
		}
		seen[d.Name] = true
		names = append(names, d.Name)
	}
	return strings.Join(names, ","), nil
}

func buildElasticCoordinatorArgs(resources *inferenceResources, config inferenceServerConfig, plan *protocol.ElasticComputePlan, limits protocol.ElasticComputeLimits, endpoints map[int]string, devices []elasticCoordinatorDevice) ([]string, []string, error) {
	layout, err := buildElasticCUDAExecutionLayout(plan, limits)
	if err != nil {
		return nil, nil, err
	}
	inputs, err := buildElasticCUDAExecutionInputs(plan, limits, endpoints)
	if err != nil {
		return nil, nil, err
	}
	names, err := elasticCoordinatorDeviceList(layout, endpoints, devices)
	if err != nil {
		return nil, nil, err
	}
	if resources == nil || resources.Model == nil || resources.Runtime == nil || !runtimeSupportsRPC(resources.Runtime) || resources.Model.ID != plan.ModelID || config.ContextTokens != plan.ContextTokens || resources.Model.DownloadBytes <= 0 {
		return nil, nil, fmt.Errorf("elastic coordinator resource mismatch")
	}
	for _, a := range layout.Local {
		if a.RuntimeID != resources.Runtime.ID {
			return nil, nil, fmt.Errorf("elastic coordinator runtime mismatch")
		}
	}
	config.GPUDevice = 0
	original, err := buildInferenceServerArgs(resources, config)
	if err != nil {
		return nil, nil, err
	}
	// The base builder has a known option schema. Replace only the device
	// and verbosity values; preserve its cache types and explicit fit=off.
	args := append([]string(nil), original...)
	deviceCount, verbosityCount := 0, 0
	for i := 0; i < len(args); {
		switch args[i] {
		case "--no-context-shift", "--jinja":
			i++
			continue
		case "--device", "--verbosity", "--model", "--alias", "--host", "--port", "--api-key", "--ctx-size", "--parallel", "--n-gpu-layers", "--fit", "--cache-type-k", "--cache-type-v", "--log-colors", "--batch-size", "--ubatch-size", "--chat-template":
			if i+1 >= len(args) {
				return nil, nil, fmt.Errorf("incomplete base inference argument")
			}
			if args[i] == "--device" {
				args[i+1] = names
				deviceCount++
			}
			if args[i] == "--verbosity" {
				args[i+1] = "5"
				verbosityCount++
			}
			i += 2
		default:
			return nil, nil, fmt.Errorf("unexpected base inference argument")
		}
	}
	if deviceCount != 1 || verbosityCount != 1 {
		return nil, nil, fmt.Errorf("invalid base inference device arguments")
	}
	if inputs.RPCArgument != "" {
		args = append([]string{"--rpc", inputs.RPCArgument}, args...)
	}
	if len(layout.Ordered) > 1 {
		args = append(args, "--split-mode", "layer", "--tensor-split", inputs.PlannedTensorSplit)
	}
	args = append(args, "--no-warmup", "--no-cache-prompt", "--cache-ram", "0", "--no-cache-idle-slots", "--cache-reuse", "0")
	environment := append(runtimeProbeEnvironment(resources.RuntimeDirectory), "CUDA_DEVICE_ORDER=PCI_BUS_ID", "CUDA_VISIBLE_DEVICES="+inputs.CUDAVisibleDevices, "GGML_RPC_NO_RDMA=1")
	return args, environment, nil
}
