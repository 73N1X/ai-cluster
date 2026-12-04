package main

import (
	"ai-cluster/protocol"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestElasticRuntimeProviderApproval(
	t *testing.T,
) {

	d := &protocol.RuntimeDistribution{

		ID: "cuda-test",

		Engine: "llama.cpp",

		Backend: "CUDA",

		Version: "test",

		Executables: map[string]string{
			"server": "llama-server.exe",
		},

		Packages: []protocol.RuntimePackage{
			{
				Filename: "test.zip",

				Files: []protocol.RuntimeFile{
					{
						Path:   "llama-server.exe",
						SHA256: strings.Repeat("a", 64),
						Size:   123,
					},
				},
			},
		},
	}

	digest, err :=
		elasticRuntimeDistributionFingerprint(d)

	if err != nil {
		t.Fatal(err)
	}

	if err := checkElasticRuntimeApproval(
		d, nil,
	); err == nil {

		t.Fatal("empty policy approved a runtime")
	}

	approved := map[string]string{
		d.ID: digest,
	}

	if err := checkElasticRuntimeApproval(
		d, approved,
	); err != nil {

		t.Fatal(err)
	}

	d.Packages[0].Files[0].SHA256 =
		strings.Repeat("b", 64)

	if err := checkElasticRuntimeApproval(
		d, approved,
	); err == nil {

		t.Fatal("changed binary manifest approved")
	}

	if err := checkElasticRuntimeApproval(
		nil, approved,
	); err == nil {

		t.Fatal("nil distribution approved")
	}
}

func TestElasticRuntimeProviderArgs(
	t *testing.T,
) {

	for _, topology := range [][]int{
		{1},
		{1, 1},
		{1, 1, 2, 3, 3},
	} {

		plan, inputs, _, _, _ :=
			elasticEvidenceFixture(
				t,
				topology...,
			)

		args, err :=
			elasticRuntimeProbeArgs(
				plan, inputs,
			)

		if err != nil {
			t.Fatal(err)
		}

		expected := []string{
			"--log-colors", "off",
		}

		if inputs.RPCArgument != "" {

			expected = append(
				expected,
				"--rpc",
				inputs.RPCArgument,
			)
		}

		expected = append(
			expected,
			"--list-devices",
		)

		if !reflect.DeepEqual(
			args, expected,
		) {

			t.Fatal("incorrect probe arguments")
		}

		mutated := *inputs

		mutated.CUDAVisibleDevices =
			"unexpected"

		if _, err := elasticRuntimeProbeArgs(
			plan, &mutated,
		); err == nil {

			t.Fatal("unexpected GPU mask accepted")
		}

		mutated = *inputs

		mutated.RPCArgument =
			"192.0.2.1:50052"

		if _, err := elasticRuntimeProbeArgs(
			plan, &mutated,
		); err == nil {

			t.Fatal("untrusted endpoint accepted")
		}

		mutated = *inputs

		mutated.ExpectedAllocationOrder = nil

		if _, err := elasticRuntimeProbeArgs(
			plan, &mutated,
		); err == nil {

			t.Fatal("missing allocation order accepted")
		}
	}
}

type elasticRuntimeProviderFakeProcess struct {
	done chan struct{}

	stopped bool

	closeOnStop bool

	code uint32

	err error
}

func (p *elasticRuntimeProviderFakeProcess) Done() <-chan struct{} {

	return p.done
}

func (p *elasticRuntimeProviderFakeProcess) Stop() {

	p.stopped = true

	if p.closeOnStop {
		close(p.done)
	}
}

func (p *elasticRuntimeProviderFakeProcess) Wait() (uint32, error) {

	<-p.done

	return p.code, p.err
}

func TestElasticRuntimeProviderCleanup(
	t *testing.T,
) {

	cases := []struct {
		name string

		finished bool

		cancel bool

		closeOnStop bool

		waitFailure bool

		uncertain bool

		wantError bool

		code uint32
	}{

		{
			name:     "success",
			finished: true,
		},

		{
			name:      "nonzero",
			finished:  true,
			code:      1,
			wantError: true,
		},

		{
			name:        "wait-error",
			finished:    true,
			waitFailure: true,
			uncertain:   true,
			wantError:   true,
		},

		{
			name:        "cancel-clean",
			cancel:      true,
			closeOnStop: true,
			wantError:   true,
		},

		{
			name:      "cancel-uncertain",
			cancel:    true,
			uncertain: true,
			wantError: true,
		},

		{
			name:        "cancel-wait-error",
			cancel:      true,
			closeOnStop: true,
			waitFailure: true,
			uncertain:   true,
			wantError:   true,
		},
	}

	for _, tc := range cases {

		t.Run(tc.name, func(t *testing.T) {

			ctx, cancel :=
				context.WithCancel(
					context.Background(),
				)

			defer cancel()

			p := &elasticRuntimeProviderFakeProcess{

				done: make(chan struct{}),

				closeOnStop: tc.closeOnStop,

				code: tc.code,
			}

			if tc.finished {
				close(p.done)
			}

			if tc.cancel {
				cancel()
			}

			if tc.waitFailure {
				p.err = errors.New("wait failed")
			}

			err := waitElasticRuntimeProbe(
				ctx,
				p,
				5*time.Millisecond,
			)

			if (err != nil) != tc.wantError ||
				errors.Is(
					err,
					errElasticRuntimeProbeCleanupUnconfirmed,
				) != tc.uncertain {

				t.Fatalf(
					"unexpected cleanup result: %v",
					err,
				)
			}

			if tc.cancel && !p.stopped {

				t.Fatal(
					"cancelled process not stopped",
				)
			}
		})
	}
}

func TestElasticRuntimeProviderUncertainPropagation(
	t *testing.T,
) {

	sentinel := errors.Join(
		context.DeadlineExceeded,
		errElasticRuntimeProbeCleanupUnconfirmed,
	)

	hooks := elasticCoordinatorHooks{

		proxies: func(
			context.Context,
		) (*elasticCoordinatorProxies, error) {

			return &elasticCoordinatorProxies{

				endpoints: map[int]string{},

				close: func() {},
			}, nil
		},

		start: func(
			context.Context,
			map[int]string,
		) (*elasticCoordinatorServer, bool, error) {

			return nil, errors.Is(
				sentinel,
				errElasticRuntimeProbeCleanupUnconfirmed,
			), sentinel
		},

		running: func(context.Context) error {

			t.Fatal(
				"running callback reached after failed probe",
			)

			return nil
		},
	}

	_, clean, err :=
		runElasticCoordinatorGroup(
			context.Background(),
			hooks,
		)

	if clean ||
		!errors.Is(
			err,
			errElasticRuntimeProbeCleanupUnconfirmed,
		) {

		t.Fatalf(
			"uncertain cleanup lost: clean=%v err=%v",
			clean,
			err,
		)
	}
}
