package main

import (
	"ai-cluster/protocol"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Process handles remain owned by the group until cleanup is confirmed.
// Stop and Wait are separate so every process receives a stop request
// before waiting for any one process to exit.
type elasticParticipantProcess struct {
	port  int
	done  <-chan struct{}
	stop  func()
	wait  func() error
	ready func(context.Context) error
}

type elasticParticipantProxy struct {
	done  <-chan struct{}
	close func()
}

type elasticParticipantHooks struct {
	start func(context.Context, protocol.ElasticIndexedAllocation) (*elasticParticipantProcess, error)
	proxy func(context.Context, map[int]int) (*elasticParticipantProxy, error)
	ready func(context.Context) error
}

// The bool is cleanup evidence, not a remote acknowledgement. A failed
// process launch without a handle is conservatively considered uncertain.
// The caller must retain/quarantine admission on uncertain cleanup.
func runElasticParticipantGroup(
	parent context.Context,
	allocations []protocol.ElasticIndexedAllocation,
	hooks elasticParticipantHooks,
) (bool, error) {

	return runElasticParticipantGroupWithCleanupTimeout(
		parent,
		allocations,
		hooks,
		elasticParticipantCleanupTimeout,
	)
}

func runElasticParticipantGroupWithCleanupTimeout(
	parent context.Context,
	allocations []protocol.ElasticIndexedAllocation,
	hooks elasticParticipantHooks,
	cleanupTimeout time.Duration,
) (clean bool, err error) {

	if parent == nil || len(allocations) == 0 || hooks.start == nil || hooks.proxy == nil || hooks.ready == nil {
		return true, fmt.Errorf("invalid elastic participant group")
	}
	indices := make(map[int]bool, len(allocations))
	for _, a := range allocations {
		if a.AllocationIndex < 0 || indices[a.AllocationIndex] {
			return true, fmt.Errorf("invalid elastic allocation index")
		}
		indices[a.AllocationIndex] = true
	}
	ctx, cancel := context.WithCancelCause(parent)
	clean = true
	var processes []*elasticParticipantProcess
	var proxy *elasticParticipantProxy
	var watchers sync.WaitGroup
	watch := func(done <-chan struct{}, reason error) {
		watchers.Add(1)
		go func() {
			defer watchers.Done()
			select {
			case <-done:
				cancel(reason)
			case <-ctx.Done():
			}
		}()
	}

	defer func() {

		cancel(nil)

		cleanupCtx, cleanupCancel :=
			context.WithTimeout(
				context.Background(),
				cleanupTimeout,
			)

		defer cleanupCancel()

		recordError := func(e error) {

			if e != nil {

				clean = false

				err = errors.Join(err, e)
			}
		}

		// Preserve the original proxy-first contract.
		if proxy != nil {

			recordError(
				elasticCleanupSignal(
					cleanupCtx,
					proxy.close,
				),
			)

			if proxy.done == nil {

				clean = false

			} else {

				select {

				case <-proxy.done:

				default:

					clean = false
				}
			}
		}

		// Request every process stop before beginning
		// process verification. Even if the deadline
		// expires, remaining stop calls are scheduled.
		for _, p := range processes {

			recordError(
				elasticCleanupSignal(
					cleanupCtx,
					p.stop,
				),
			)
		}

		// Keep the original deterministic wait order.
		for _, p := range processes {

			if e := elasticCleanupWait(
				cleanupCtx,
				p.done,
				p.wait,
			); e != nil {

				recordError(
					fmt.Errorf(
						"elastic RPC cleanup failed: %w",
						e,
					),
				)
			}
		}

		watchers.Wait()

		if !clean {

			err = errors.Join(
				err,
				errors.New(
					"elastic participant cleanup unconfirmed",
				),
			)
		}
	}()

	ports := make(map[int]int, len(allocations))
	usedPorts := make(map[int]bool, len(allocations))
	for _, a := range allocations {
		if ctx.Err() != nil {
			return clean, context.Cause(ctx)
		}
		p, startErr := hooks.start(ctx, a)
		if p != nil {
			processes = append(processes, p)
		}
		if startErr != nil {
			if p == nil {
				clean = false
			}
			return clean, fmt.Errorf("elastic allocation %d startup: %w", a.AllocationIndex, startErr)
		}
		if p == nil || p.done == nil || p.stop == nil || p.wait == nil || p.ready == nil {
			clean = false
			return clean, fmt.Errorf("invalid elastic process handle")
		}
		if p.port < 1024 || p.port > 65535 || usedPorts[p.port] {
			return clean, fmt.Errorf("invalid or duplicate elastic RPC port")
		}
		usedPorts[p.port] = true
		ports[a.AllocationIndex] = p.port
		watch(p.done, fmt.Errorf("elastic RPC allocation %d exited", a.AllocationIndex))
		if e := p.ready(ctx); e != nil {
			return clean, fmt.Errorf("elastic allocation %d readiness: %w", a.AllocationIndex, e)
		}
	}
	if ctx.Err() != nil {
		return clean, context.Cause(ctx)
	}
	proxy, err = hooks.proxy(ctx, ports)
	if err != nil {
		return clean, err
	}
	if proxy == nil || proxy.done == nil || proxy.close == nil {
		clean = false
		return clean, fmt.Errorf("invalid elastic proxy handle")
	}
	watch(proxy.done, errors.New("elastic participant proxy exited"))
	// Check handles synchronously as well: a watcher may not have run yet.
	for _, p := range processes {
		select {
		case <-p.done:
			return clean, errors.New("elastic RPC process exited before readiness")
		default:
		}
	}
	select {
	case <-proxy.done:
		return clean, errors.New("elastic proxy exited before readiness")
	default:
	}
	if ctx.Err() != nil {
		return clean, context.Cause(ctx)
	}
	if e := hooks.ready(ctx); e != nil {
		return clean, e
	}
	<-ctx.Done()
	return clean, context.Cause(ctx)
}
