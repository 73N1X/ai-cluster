package main

import (
	"ai-cluster/protocol"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

const elasticCoordinatorCleanupTimeout = 30 * time.Second

type elasticCoordinatorServer struct {
	done      <-chan struct{}
	stop      func()
	wait      func() error
	ready     func(context.Context) error
	placement func(context.Context) error
	complete  func(context.Context) (protocol.InferenceResult, error)
}

type elasticCoordinatorProxies struct {
	endpoints map[int]string
	done      []<-chan struct{}
	close     func()
}

type elasticCoordinatorHooks struct {
	proxies func(context.Context) (*elasticCoordinatorProxies, error)
	start   func(context.Context, map[int]string) (*elasticCoordinatorServer, bool, error)
	running func(context.Context) error
}

// A clean result is local cleanup evidence only. The caller must retain its
// Worker lease on uncertainty; never send a remote acknowledgement here.
func runElasticCoordinatorGroup(parent context.Context, hooks elasticCoordinatorHooks) (result protocol.InferenceResult, clean bool, err error) {
	if parent == nil || hooks.proxies == nil || hooks.start == nil || hooks.running == nil {
		return result, true, errors.New("invalid elastic coordinator hooks")
	}
	ctx, cancel := context.WithCancelCause(parent)
	clean = true
	var proxies *elasticCoordinatorProxies
	var server *elasticCoordinatorServer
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

		cleanupCtx, stop :=
			context.WithTimeout(
				context.Background(),
				elasticCoordinatorCleanupTimeout,
			)

		defer stop()

		recordError := func(e error) {

			if e != nil {

				clean = false

				err = errors.Join(err, e)
			}
		}

		// Keep the coordinator's existing process-first
		// cleanup ordering.
		if server != nil {

			recordError(
				elasticCleanupSignal(
					cleanupCtx,
					server.stop,
				),
			)
		}

		if proxies != nil {

			recordError(
				elasticCleanupSignal(
					cleanupCtx,
					proxies.close,
				),
			)

			for _, done := range proxies.done {

				if done == nil {

					clean = false

					continue
				}

				select {

				case <-done:

				default:

					clean = false
				}
			}
		}

		if server != nil {

			if e := elasticCleanupWait(
				cleanupCtx,
				server.done,
				server.wait,
			); e != nil {

				recordError(
					fmt.Errorf(
						"elastic coordinator process cleanup: %w",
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
					"elastic coordinator cleanup unconfirmed",
				),
			)
		}

		if err != nil {
			result = protocol.InferenceResult{}
		}
	}()

	if ctx.Err() != nil {
		return result, clean, context.Cause(ctx)
	}
	proxies, err = hooks.proxies(ctx)
	if err != nil {
		if proxies == nil {
			clean = false
		}
		return result, clean, err
	}
	if proxies == nil || proxies.close == nil || len(proxies.done) != len(proxies.endpoints) {
		clean = false
		return result, clean, errors.New("invalid elastic coordinator proxy group")
	}
	for _, done := range proxies.done {
		if done == nil {
			clean = false
			return result, clean, errors.New("invalid elastic proxy handle")
		}
		watch(done, errors.New("elastic coordinator proxy exited"))
	}
	check := func() error {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		for _, done := range proxies.done {
			select {
			case <-done:
				return errors.New("elastic coordinator proxy exited")
			default:
			}
		}
		if server != nil {
			select {
			case <-server.done:
				return errors.New("elastic coordinator server exited")
			default:
			}
		}
		return nil
	}
	if err = check(); err != nil {
		return result, clean, err
	}
	var launchAttempted bool
	server, launchAttempted, err = hooks.start(ctx, proxies.endpoints)
	if err != nil {
		if server == nil && launchAttempted {
			clean = false
		}
		return result, clean, err
	}
	if server == nil || server.done == nil || server.stop == nil || server.wait == nil || server.ready == nil || server.placement == nil || server.complete == nil {
		clean = false
		return result, clean, errors.New("invalid elastic coordinator server handle")
	}
	watch(server.done, errors.New("elastic coordinator server exited"))
	if err = check(); err != nil {
		return result, clean, err
	}
	if err = server.ready(ctx); err != nil {
		return result, clean, err
	}
	if err = check(); err != nil {
		return result, clean, err
	}
	if err = server.placement(ctx); err != nil {
		return result, clean, err
	}
	if err = check(); err != nil {
		return result, clean, err
	}
	if err = hooks.running(ctx); err != nil {
		return result, clean, err
	}
	if err = check(); err != nil {
		return result, clean, err
	}
	result, err = server.complete(ctx)
	if err != nil {
		return result, clean, err
	}
	if err = check(); err != nil {
		return result, clean, err
	}
	return result, clean, nil
}
