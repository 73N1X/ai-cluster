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
	"time"
)

type elasticParticipantFake struct {
	mu                                                     sync.Mutex
	events                                                 []string
	dones                                                  map[int]chan struct{}
	once                                                   map[int]*sync.Once
	ready                                                  chan struct{}
	proxyDone                                              chan struct{}
	proxyOnce                                              sync.Once
	startFailure, readyFailure, waitFailure, duplicatePort int
	proxyFailure                                           bool
}

func newElasticParticipantFake() *elasticParticipantFake {
	return &elasticParticipantFake{dones: map[int]chan struct{}{}, once: map[int]*sync.Once{}, ready: make(chan struct{}), proxyDone: make(chan struct{}), startFailure: -1, readyFailure: -1, waitFailure: -1, duplicatePort: -1}
}
func (f *elasticParticipantFake) event(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, s)
}
func (f *elasticParticipantFake) hooks() elasticParticipantHooks {
	return elasticParticipantHooks{
		start: func(ctx context.Context, a protocol.ElasticIndexedAllocation) (*elasticParticipantProcess, error) {
			i := a.AllocationIndex
			f.event(fmt.Sprintf("start:%d", i))
			if i == f.startFailure {
				return nil, errors.New("injected launch failure")
			}
			d := make(chan struct{})
			once := new(sync.Once)
			f.dones[i] = d
			f.once[i] = once
			port := 20000 + i
			if i == f.duplicatePort {
				port = 20010
			}
			return &elasticParticipantProcess{port: port, done: d, stop: func() { f.event(fmt.Sprintf("stop:%d", i)); once.Do(func() { close(d) }) }, wait: func() error {
				f.event(fmt.Sprintf("wait:%d", i))
				if i == f.waitFailure {
					return errors.New("injected wait failure")
				}
				return nil
			}, ready: func(context.Context) error {
				f.event(fmt.Sprintf("ready:%d", i))
				if i == f.readyFailure {
					return errors.New("injected readiness failure")
				}
				return nil
			}}, nil
		},
		proxy: func(ctx context.Context, ports map[int]int) (*elasticParticipantProxy, error) {
			f.event("proxy:start")
			if f.proxyFailure {
				return nil, errors.New("injected proxy failure")
			}
			expected := make(map[int]int, len(f.dones))
			for i := range f.dones {
				expected[i] = 20000 + i
			}
			if !reflect.DeepEqual(ports, expected) {
				return nil, fmt.Errorf("incorrect port mapping: %v", ports)
			}
			return &elasticParticipantProxy{done: f.proxyDone, close: func() { f.event("proxy:close"); f.proxyOnce.Do(func() { close(f.proxyDone) }) }}, nil
		},
		ready: func(ctx context.Context) error { f.event("group:ready"); close(f.ready); return nil },
	}
}
func elasticParticipantTestAllocations() []protocol.ElasticIndexedAllocation {
	return []protocol.ElasticIndexedAllocation{{AllocationIndex: 10}, {AllocationIndex: 20}, {AllocationIndex: 30}}
}
func (f *elasticParticipantFake) assertCleanup(t *testing.T, want []string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	var cleanup []string
	for _, e := range f.events {
		if strings.HasPrefix(e, "stop:") || strings.HasPrefix(e, "wait:") || e == "proxy:close" {
			cleanup = append(cleanup, e)
		}
	}
	if !reflect.DeepEqual(cleanup, want) {
		t.Fatalf("cleanup=%v want=%v; events=%v", cleanup, want, f.events)
	}
}
func TestElasticParticipantGroupStop(t *testing.T) {
	f := newElasticParticipantFake()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type result struct {
		clean bool
		err   error
	}
	done := make(chan result, 1)
	go func() {
		clean, err := runElasticParticipantGroup(ctx, elasticParticipantTestAllocations(), f.hooks())
		done <- result{clean, err}
	}()
	select {
	case <-f.ready:
	case <-time.After(2 * time.Second):
		t.Fatal("not ready")
	}
	cancel()
	select {
	case r := <-done:
		if !r.clean || !errors.Is(r.err, context.Canceled) {
			t.Fatalf("cleanup=%t err=%v", r.clean, r.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cleanup timeout")
	}
	f.assertCleanup(t, []string{"proxy:close", "stop:10", "stop:20", "stop:30", "wait:10", "wait:20", "wait:30"})
}
func TestElasticParticipantGroupProcessExit(t *testing.T) {
	for _, proxyExit := range []bool{false, true} {
		t.Run(fmt.Sprint(proxyExit), func(t *testing.T) {
			f := newElasticParticipantFake()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				clean, err := runElasticParticipantGroup(ctx, elasticParticipantTestAllocations(), f.hooks())
				if !clean {
					err = fmt.Errorf("uncertain cleanup: %w", err)
				}
				done <- err
			}()
			select {
			case <-f.ready:
			case <-time.After(2 * time.Second):
				t.Fatal("not ready")
			}
			if proxyExit {
				f.proxyOnce.Do(func() { close(f.proxyDone) })
			} else {
				f.once[20].Do(func() { close(f.dones[20]) })
			}
			select {
			case err := <-done:
				if err == nil || !strings.Contains(err.Error(), "exited") || strings.Contains(err.Error(), "uncertain cleanup") {
					t.Fatalf("unexpected error: %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("cleanup timeout")
			}
			f.assertCleanup(t, []string{"proxy:close", "stop:10", "stop:20", "stop:30", "wait:10", "wait:20", "wait:30"})
		})
	}
}
func TestElasticParticipantGroupStartupRollback(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*elasticParticipantFake)
		clean  bool
		want   []string
	}{
		{"launch", func(f *elasticParticipantFake) { f.startFailure = 20 }, false, []string{"stop:10", "wait:10"}},
		{"readiness", func(f *elasticParticipantFake) { f.readyFailure = 20 }, true, []string{"stop:10", "stop:20", "wait:10", "wait:20"}},
		{"duplicate-port", func(f *elasticParticipantFake) { f.duplicatePort = 20 }, true, []string{"stop:10", "stop:20", "wait:10", "wait:20"}},
		{"proxy", func(f *elasticParticipantFake) { f.proxyFailure = true }, true, []string{"stop:10", "stop:20", "stop:30", "wait:10", "wait:20", "wait:30"}},
		{"uncertain-wait", func(f *elasticParticipantFake) { f.readyFailure = 20; f.waitFailure = 10 }, false, []string{"stop:10", "stop:20", "wait:10", "wait:20"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newElasticParticipantFake()
			tc.mutate(f)
			clean, err := runElasticParticipantGroup(context.Background(), elasticParticipantTestAllocations(), f.hooks())
			if err == nil || clean != tc.clean {
				t.Fatalf("clean=%t err=%v", clean, err)
			}
			select {
			case <-f.ready:
				t.Fatal("failed group announced ready")
			default:
			}
			f.assertCleanup(t, tc.want)
		})
	}
}
func TestElasticParticipantGroupCancelDuringReadiness(t *testing.T) {
	f := newElasticParticipantFake()
	h := f.hooks()
	start := h.start
	entered := make(chan struct{})
	h.start = func(ctx context.Context, a protocol.ElasticIndexedAllocation) (*elasticParticipantProcess, error) {
		p, e := start(ctx, a)
		if a.AllocationIndex == 20 {
			p.ready = func(ctx context.Context) error { close(entered); <-ctx.Done(); return ctx.Err() }
		}
		return p, e
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan bool, 1)
	go func() {
		clean, err := runElasticParticipantGroup(ctx, elasticParticipantTestAllocations(), h)
		done <- clean && errors.Is(err, context.Canceled)
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("not preparing")
	}
	cancel()
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("cleanup not confirmed")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cleanup timeout")
	}
	f.assertCleanup(t, []string{"stop:10", "stop:20", "wait:10", "wait:20"})
}
func TestElasticParticipantGroupRejectDuplicateAllocation(t *testing.T) {
	f := newElasticParticipantFake()
	a := elasticParticipantTestAllocations()
	a[1] = a[0]
	clean, err := runElasticParticipantGroup(context.Background(), a, f.hooks())
	if !clean || err == nil || len(f.events) != 0 {
		t.Fatalf("invalid allocation was started: %v", f.events)
	}
}

func TestElasticParticipantGroupScaling(t *testing.T) {
	for _, count := range []int{1, 8, 32} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			f := newElasticParticipantFake()
			h := f.hooks()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			a := make([]protocol.ElasticIndexedAllocation, count)
			for i := range a {
				a[i].AllocationIndex = 100 + i
			}
			ready := h.ready
			h.ready = func(ctx context.Context) error {
				if err := ready(ctx); err != nil {
					return err
				}
				cancel()
				return nil
			}
			clean, err := runElasticParticipantGroup(ctx, a, h)
			if !clean || !errors.Is(err, context.Canceled) {
				t.Fatalf("clean=%t err=%v", clean, err)
			}
			want := []string{"proxy:close"}
			for _, x := range a {
				want = append(want, fmt.Sprintf("stop:%d", x.AllocationIndex))
			}
			for _, x := range a {
				want = append(want, fmt.Sprintf("wait:%d", x.AllocationIndex))
			}
			f.assertCleanup(t, want)
		})
	}
}
