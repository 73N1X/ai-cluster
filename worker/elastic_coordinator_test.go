package main

import (
	"ai-cluster/protocol"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestElasticCoordinatorDeviceMapping(t *testing.T) {
	for _, workers := range [][]int{{1}, {1, 1, 1}, {1, 2, 3}, {1, 1, 2, 3, 3}} {
		plan, limits := elasticCUDATestPlan(workers...)
		layout, err := buildElasticCUDAExecutionLayout(plan, limits)
		if err != nil {
			t.Fatal(err)
		}
		endpoints := map[int]string{}
		devices := make([]elasticCoordinatorDevice, len(workers))
		local, remote := 0, 0
		for i, w := range workers {
			d := elasticCoordinatorDevice{AllocationIndex: i}
			if w == 1 {
				d.Name = fmt.Sprintf("CUDA%d", local)
				local++
			} else {
				d.Name = fmt.Sprintf("RPC%d", remote)
				remote++
				d.Endpoint = fmt.Sprintf("127.0.0.1:%d", 31000+i)
				endpoints[i] = d.Endpoint
			}
			devices[i] = d
		}
		names, err := elasticCoordinatorDeviceList(layout, endpoints, devices)
		if err != nil || len(strings.Split(names, ",")) != len(workers) {
			t.Fatalf("mapping failed: %s %v", names, err)
		}
		mutations := []func([]elasticCoordinatorDevice){func(d []elasticCoordinatorDevice) { d[0].Name = "CUDA99" }, func(d []elasticCoordinatorDevice) { d[0].AllocationIndex = -1 }}
		if remote > 0 {
			mutations = append(mutations, func(d []elasticCoordinatorDevice) { d[len(d)-1].Endpoint = "127.0.0.1:9999" }, func(d []elasticCoordinatorDevice) { d[len(d)-1].Name = "CUDA0" })
		}
		for _, mutate := range mutations {
			copyD := append([]elasticCoordinatorDevice(nil), devices...)
			mutate(copyD)
			if _, err := elasticCoordinatorDeviceList(layout, endpoints, copyD); err == nil {
				t.Fatal("invalid device mapping accepted")
			}
		}
	}
}

func TestElasticCoordinatorGroupLifecycle(t *testing.T) {
	for _, phase := range []string{"success", "proxy", "preflight", "launch", "ready", "placement", "running", "complete", "proxy-exit", "process-exit", "wait", "cancel"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			processDone, proxyDone := make(chan struct{}), make(chan struct{})
			var procOnce, proxyOnce sync.Once
			var calls []string
			failure := errors.New("injected failure")
			closeProxy := func() { proxyOnce.Do(func() { close(proxyDone) }) }
			closeProcess := func() { procOnce.Do(func() { close(processDone) }) }
			hooks := elasticCoordinatorHooks{
				proxies: func(context.Context) (*elasticCoordinatorProxies, error) {
					calls = append(calls, "proxies")
					if phase == "proxy" {
						return nil, failure
					}
					return &elasticCoordinatorProxies{endpoints: map[int]string{1: "127.0.0.1:31001"}, done: []<-chan struct{}{proxyDone}, close: closeProxy}, nil
				},
				start: func(context.Context, map[int]string) (*elasticCoordinatorServer, bool, error) {
					calls = append(calls, "start")
					if phase == "preflight" {
						return nil, false, failure
					}
					if phase == "launch" {
						return nil, true, failure
					}
					return &elasticCoordinatorServer{done: processDone, stop: closeProcess, wait: func() error {
						if phase == "wait" {
							return failure
						}
						return nil
					},
						ready: func(context.Context) error {
							calls = append(calls, "ready")
							if phase == "ready" {
								return failure
							}
							if phase == "proxy-exit" {
								closeProxy()
							}
							if phase == "process-exit" {
								closeProcess()
							}
							return nil
						},
						placement: func(context.Context) error {
							calls = append(calls, "placement")
							if phase == "placement" {
								return failure
							}
							return nil
						},
						complete: func(context.Context) (protocol.InferenceResult, error) {
							calls = append(calls, "complete")
							if phase == "complete" {
								return protocol.InferenceResult{}, failure
							}
							return protocol.InferenceResult{Backend: "CUDA"}, nil
						},
					}, true, nil
				},
				running: func(context.Context) error {
					calls = append(calls, "running")
					if phase == "running" {
						return failure
					}
					if phase == "cancel" {
						cancel()
					}
					return nil
				},
			}
			result, clean, err := runElasticCoordinatorGroup(ctx, hooks)
			if phase == "success" {
				if err != nil || !clean || result.Backend != "CUDA" || !reflect.DeepEqual(calls, []string{"proxies", "start", "ready", "placement", "running", "complete"}) {
					t.Fatalf("success failed: clean=%v err=%v calls=%v", clean, err, calls)
				}
			} else {
				if err == nil || result.Backend != "" {
					t.Fatal("failure returned usable inference")
				}
				wantClean := phase != "proxy" && phase != "launch" && phase != "wait"
				if clean != wantClean {
					t.Fatalf("cleanup=%v want=%v err=%v", clean, wantClean, err)
				}
				if phase != "complete" && phase != "wait" {
					for _, c := range calls {
						if c == "complete" {
							t.Fatal("request executed before verification")
						}
					}
				}
			}
			if phase != "proxy" {
				select {
				case <-proxyDone:
				default:
					t.Fatal("proxy not closed")
				}
			}
			if phase != "proxy" && phase != "preflight" && phase != "launch" {
				select {
				case <-processDone:
				default:
					t.Fatal("process not stopped")
				}
			}
		})
	}
}

func TestElasticCoordinatorGroupNoRemote(t *testing.T) {
	done := make(chan struct{})
	hooks := elasticCoordinatorHooks{
		proxies: func(context.Context) (*elasticCoordinatorProxies, error) {
			return &elasticCoordinatorProxies{endpoints: map[int]string{}, close: func() {}}, nil
		},
		start: func(context.Context, map[int]string) (*elasticCoordinatorServer, bool, error) {
			return &elasticCoordinatorServer{done: done, stop: func() { close(done) }, wait: func() error { return nil }, ready: func(context.Context) error { return nil }, placement: func(context.Context) error { return nil }, complete: func(context.Context) (protocol.InferenceResult, error) {
				return protocol.InferenceResult{Backend: "CUDA"}, nil
			}}, true, nil
		},
		running: func(context.Context) error { return nil },
	}
	_, clean, err := runElasticCoordinatorGroup(context.Background(), hooks)
	if !clean || err != nil {
		t.Fatalf("local execution: %v %v", clean, err)
	}
}
