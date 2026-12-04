package main

import (
	"ai-cluster/protocol"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// Bind the entire runtime distribution, including
// executable paths and signed-catalog file hashes.
// A fingerprint alone does not prove source provenance.
func elasticRuntimeDistributionFingerprint(
	d *protocol.RuntimeDistribution,
) (string, error) {
	return protocol.ElasticRuntimeDistributionFingerprint(d)
}

func checkElasticRuntimeApproval(
	d *protocol.RuntimeDistribution,
	approved map[string]string,
) error {

	fingerprint, err :=
		elasticRuntimeDistributionFingerprint(d)

	if err != nil {
		return err
	}

	expected, ok := approved[d.ID]

	if !ok || expected != fingerprint {

		return fmt.Errorf(
			"elastic runtime distribution is not approved for pinned evidence adapter",
		)
	}

	return nil
}

var errElasticRuntimeProbeCleanupUnconfirmed = errors.New(
	"elastic runtime enumeration cleanup unconfirmed",
)

type elasticRuntimeProbeProcess interface {
	Done() <-chan struct{}
	Stop()
	Wait() (uint32, error)
}

// Never treat a timeout as confirmation that
// the enumeration process has been terminated.
func waitElasticRuntimeProbe(
	ctx context.Context,
	p elasticRuntimeProbeProcess,
	cleanupTimeout time.Duration,
) error {

	if p == nil || p.Done() == nil {
		return errElasticRuntimeProbeCleanupUnconfirmed
	}

	select {

	case <-p.Done():

		code, err := p.Wait()

		if err != nil {

			return errors.Join(
				errElasticRuntimeProbeCleanupUnconfirmed,
				err,
			)
		}

		if ctx.Err() != nil {
			return ctx.Err()
		}

		if code != 0 {

			return fmt.Errorf(
				"elastic runtime enumeration exited with code %d",
				code,
			)
		}

		return nil

	case <-ctx.Done():

		p.Stop()

		timer := time.NewTimer(cleanupTimeout)

		defer timer.Stop()

		select {

		case <-p.Done():

			_, err := p.Wait()

			if err != nil {

				return errors.Join(
					ctx.Err(),
					errElasticRuntimeProbeCleanupUnconfirmed,
					err,
				)
			}

			return ctx.Err()

		case <-timer.C:

			return errors.Join(
				ctx.Err(),
				errElasticRuntimeProbeCleanupUnconfirmed,
			)
		}
	}
}

// RPC registration must precede --list-devices.
// The pinned argument handler prints and exits.
func elasticRuntimeProbeArgs(
	plan *protocol.ElasticComputePlan,
	inputs *elasticCUDAExecutionInputs,
) ([]string, error) {

	layout, err := elasticPinnedLayout(plan)

	if err != nil {
		return nil, err
	}

	if inputs == nil {

		return nil, fmt.Errorf(
			"missing elastic runtime inputs",
		)
	}

	endpoints := make(map[int]string)

	if len(layout.Remote) != 0 {

		parts := strings.Split(
			inputs.RPCArgument, ",",
		)

		if len(parts) != len(layout.Remote) {

			return nil, fmt.Errorf(
				"elastic RPC endpoint count mismatch",
			)
		}

		for i, a := range layout.Remote {

			endpoints[a.AllocationIndex] = parts[i]
		}

	} else if inputs.RPCArgument != "" {

		return nil, fmt.Errorf(
			"unexpected elastic RPC endpoint",
		)
	}

	expected, err :=
		buildElasticCUDAExecutionInputs(

			plan,

			protocol.ElasticComputeLimits{
				MaxDevices: elasticPinnedGPUCeiling,
				MaxWorkers: elasticPinnedGPUCeiling,
			},

			endpoints,
		)

	if err != nil {
		return nil, err
	}

	if expected.CUDAVisibleDevices != inputs.CUDAVisibleDevices ||
		expected.RPCArgument != inputs.RPCArgument ||
		expected.PlannedTensorSplit != inputs.PlannedTensorSplit ||
		len(expected.ExpectedAllocationOrder) != len(inputs.ExpectedAllocationOrder) {

		return nil, fmt.Errorf(
			"elastic enumeration input mismatch",
		)
	}

	for i, index := range expected.ExpectedAllocationOrder {

		if index != inputs.ExpectedAllocationOrder[i] {

			return nil, fmt.Errorf(
				"elastic enumeration allocation order mismatch",
			)
		}
	}

	args := []string{
		"--log-colors", "off",
	}

	if inputs.RPCArgument != "" {

		args = append(
			args,
			"--rpc",
			inputs.RPCArgument,
		)
	}

	return append(args, "--list-devices"), nil
}

// Approvals must originate from trusted policy,
// never from incoming jobs or Worker telemetry.
//
// An empty policy denies every runtime.
// This factory is not registered with dispatch.
func newElasticPinnedRuntimeVerifier(
	policy *protocol.ElasticRuntimePolicy,
) elasticCoordinatorVerifier {
	return elasticCoordinatorVerifier{

		enumerate: func(
			ctx context.Context,
			resources *inferenceResources,
			plan *protocol.ElasticComputePlan,
			inputs *elasticCUDAExecutionInputs,
			environment []string,
		) ([]elasticCoordinatorDevice, error) {

			if err := ctx.Err(); err != nil {
				return nil, err
			}

			if resources == nil ||
				resources.Runtime == nil ||
				resources.Model == nil ||
				!runtimeSupportsRPC(resources.Runtime) {

				return nil, fmt.Errorf(
					"missing elastic pinned runtime resources",
				)
			}

			if err := policy.VerifyDistribution(resources.Runtime); err != nil {

				return nil, err
			}

			if err := policy.ValidatePlan(plan); err != nil {
				return nil, err
			}

			args, err :=
				elasticRuntimeProbeArgs(
					plan, inputs,
				)

			if err != nil {
				return nil, err
			}

			if resources.Model.ID != plan.ModelID ||
				resources.Runtime.Executables["server"] != "llama-server.exe" ||
				!filepath.IsAbs(resources.RuntimeDirectory) ||
				resources.ServerExecutable != filepath.Join(
					resources.RuntimeDirectory,
					"llama-server.exe",
				) {

				return nil, fmt.Errorf(
					"elastic runtime executable or model mismatch",
				)
			}

			for _, a := range plan.Allocations {

				if a.WorkerID == plan.CoordinatorID &&
					a.RuntimeID != resources.Runtime.ID {

					return nil, fmt.Errorf(
						"elastic coordinator runtime changed",
					)
				}

			}

			expectedEnv := append(

				runtimeProbeEnvironment(
					resources.RuntimeDirectory,
				),

				"CUDA_DEVICE_ORDER=PCI_BUS_ID",

				"CUDA_VISIBLE_DEVICES="+
					inputs.CUDAVisibleDevices,

				"GGML_RPC_NO_RDMA=1",
			)

			if len(environment) != len(expectedEnv) {

				return nil, fmt.Errorf(
					"elastic probe environment mismatch",
				)
			}

			for i, entry := range expectedEnv {

				if environment[i] != entry {

					return nil, fmt.Errorf(
						"elastic probe environment mismatch",
					)
				}
			}

			if err := verifyInstalledRuntime(
				ctx,
				resources.RuntimeDirectory,
				resources.Runtime,
			); err != nil {

				return nil, fmt.Errorf(
					"elastic runtime files failed verification: %w",
					err,
				)
			}

			probeCtx, cancel :=
				context.WithTimeout(
					ctx,
					60*time.Second,
				)

			defer cancel()

			output := newInferenceOutputBuffer(
				256 * 1024,
			)

			process, err :=
				startSupervisedInferenceProcess(

					probeCtx,

					resources.ServerExecutable,

					resources.RuntimeDirectory,

					args,

					expectedEnv,

					output,
				)

			if err != nil || process == nil {

				if process != nil {

					process.Stop()

					cancel()

					err = errors.Join(

						err,

						waitElasticRuntimeProbe(
							probeCtx,
							process,
							30*time.Second,
						),
					)
				}

				return nil, errors.Join(
					errElasticRuntimeProbeCleanupUnconfirmed,
					err,
				)
			}

			if err := waitElasticRuntimeProbe(
				probeCtx,
				process,
				30*time.Second,
			); err != nil {

				return nil, err
			}

			text, truncated := output.Snapshot()

			if truncated {

				return nil, fmt.Errorf(
					"elastic runtime enumeration output truncated",
				)
			}

			return parseElasticPinnedInventory(
				plan,
				inputs,
				text,
			)
		},

		placement: validateElasticPinnedPlacement,
	}
}
