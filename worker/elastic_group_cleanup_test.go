package main

import (
	"ai-cluster/protocol"
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestElasticBoundedCleanupPreservesOrder(
	t *testing.T,
) {

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)

	defer cancel()

	var events []string

	for _, name := range []string{
		"proxy",
		"stop-1",
		"stop-2",
	} {

		name := name

		if err := elasticCleanupSignal(
			ctx,
			func() {
				events = append(events, name)
			},
		); err != nil {

			t.Fatal(err)
		}
	}

	done := make(chan struct{})

	close(done)

	for _, name := range []string{
		"wait-1",
		"wait-2",
	} {

		name := name

		if err := elasticCleanupWait(
			ctx,
			done,
			func() error {

				events = append(events, name)

				return nil
			},
		); err != nil {

			t.Fatal(err)
		}
	}

	expected := []string{
		"proxy",
		"stop-1",
		"stop-2",
		"wait-1",
		"wait-2",
	}

	if !reflect.DeepEqual(events, expected) {

		t.Fatalf(
			"cleanup order=%v want=%v",
			events, expected,
		)
	}
}

func TestElasticBoundedCleanupSignalsAfterTimeout(
	t *testing.T,
) {

	ctx, cancel := context.WithTimeout(
		context.Background(),
		50*time.Millisecond,
	)

	defer cancel()

	unblock := make(chan struct{})
	defer close(unblock)

	err := elasticCleanupSignal(
		ctx,
		func() {
			<-unblock
		},
	)

	if !errors.Is(
		err,
		errElasticLocalCleanupUnconfirmed,
	) {

		t.Fatalf(
			"blocked signal was accepted: %v",
			err,
		)
	}

	remaining := make(chan struct{}, 3)

	// Remaining stop signals must still be issued
	// even though verification can no longer succeed.
	for i := 0; i < 3; i++ {

		err := elasticCleanupSignal(
			ctx,
			func() {
				remaining <- struct{}{}
			},
		)

		if !errors.Is(
			err,
			errElasticLocalCleanupUnconfirmed,
		) {

			t.Fatalf(
				"expired cleanup accepted: %v",
				err,
			)
		}
	}

	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()

	for i := 0; i < 3; i++ {

		select {

		case <-remaining:

		case <-timer.C:

			t.Fatal(
				"remaining stop signal was not scheduled",
			)
		}
	}
}

func TestElasticBoundedCleanupWaitRequiresDone(
	t *testing.T,
) {

	ctx, cancel := context.WithTimeout(
		context.Background(),
		50*time.Millisecond,
	)

	defer cancel()

	done := make(chan struct{})
	called := make(chan struct{}, 1)

	err := elasticCleanupWait(
		ctx,
		done,
		func() error {
			called <- struct{}{}
			return nil
		},
	)

	if !errors.Is(
		err,
		errElasticLocalCleanupUnconfirmed,
	) {

		t.Fatalf(
			"active process accepted as stopped: %v",
			err,
		)
	}

	select {

	case <-called:

		t.Fatal(
			"Wait invoked without process completion",
		)

	default:
	}
}

func TestElasticBoundedCleanupWaitError(
	t *testing.T,
) {

	done := make(chan struct{})
	close(done)

	expected := errors.New(
		"injected supervisor cleanup failure",
	)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		time.Second,
	)

	defer cancel()

	err := elasticCleanupWait(
		ctx,
		done,
		func() error {
			return expected
		},
	)

	if !errors.Is(err, expected) {

		t.Fatalf(
			"supervisor error lost: %v",
			err,
		)
	}
}

func TestElasticBoundedParticipantProxyTimeout(
	t *testing.T,
) {

	fake := newElasticParticipantFake()

	hooks := fake.hooks()

	unblock := make(chan struct{})

	defer close(unblock)

	stopSignals := make(chan int, 3)

	originalStart := hooks.start

	hooks.start = func(
		ctx context.Context,
		allocation protocol.ElasticIndexedAllocation,
	) (*elasticParticipantProcess, error) {

		p, err := originalStart(ctx, allocation)

		if err != nil || p == nil {
			return p, err
		}

		originalStop := p.stop
		index := allocation.AllocationIndex

		p.stop = func() {

			originalStop()

			stopSignals <- index
		}

		return p, nil
	}

	originalProxy := hooks.proxy

	hooks.proxy = func(
		ctx context.Context,
		ports map[int]int,
	) (*elasticParticipantProxy, error) {

		proxy, err := originalProxy(ctx, ports)

		if err != nil || proxy == nil {
			return proxy, err
		}

		originalClose := proxy.close

		proxy.close = func() {

			<-unblock

			originalClose()
		}

		return proxy, nil
	}

	ctx, cancel := context.WithCancel(
		context.Background(),
	)

	defer cancel()

	originalReady := hooks.ready

	hooks.ready = func(
		ctx context.Context,
	) error {

		if err := originalReady(ctx); err != nil {
			return err
		}

		cancel()

		return nil
	}

	clean, err :=
		runElasticParticipantGroupWithCleanupTimeout(
			ctx,
			elasticParticipantTestAllocations(),
			hooks,
			100*time.Millisecond,
		)

	if clean ||
		!errors.Is(
			err,
			errElasticLocalCleanupUnconfirmed,
		) {

		t.Fatalf(
			"blocked proxy cleanup accepted: clean=%t err=%v",
			clean, err,
		)
	}

	seen := make(map[int]bool)

	timer := time.NewTimer(2 * time.Second)

	defer timer.Stop()

	for i := 0; i < 3; i++ {

		select {

		case index := <-stopSignals:

			if seen[index] {

				t.Fatal("duplicate stop signal")
			}

			seen[index] = true

		case <-timer.C:

			t.Fatal(
				"blocked proxy prevented process stop",
			)
		}
	}

	for _, index := range []int{10, 20, 30} {

		if !seen[index] {

			t.Fatalf(
				"missing process stop for allocation %d",
				index,
			)
		}
	}
}
