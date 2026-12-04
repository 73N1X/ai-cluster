package main

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestMaintenanceContextExclusiveCancellation(t *testing.T) {
	var gate sync.RWMutex

	gate.Lock()
	defer gate.Unlock()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		100*time.Millisecond,
	)
	defer cancel()

	release, err := acquireMaintenanceContext(
		ctx, &gate, false,
	)

	if release != nil {
		release()
		t.Fatal("exclusive access unexpectedly acquired")
	}

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMaintenanceContextSharedCancellation(t *testing.T) {
	var gate sync.RWMutex

	gate.Lock()
	defer gate.Unlock()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		100*time.Millisecond,
	)
	defer cancel()

	release, err := acquireMaintenanceContext(
		ctx, &gate, true,
	)

	if release != nil {
		release()
		t.Fatal("shared access unexpectedly acquired")
	}

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMaintenanceContextCancelledBeforeAcquire(t *testing.T) {
	var gate sync.RWMutex

	ctx, cancel := context.WithCancel(
		context.Background(),
	)

	cancel()

	release, err := acquireMaintenanceContext(
		ctx, &gate, false,
	)

	if release != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled context acquired maintenance")
	}

	if !gate.TryLock() {
		t.Fatal("maintenance gate leaked")
	}

	gate.Unlock()
}

func TestMaintenanceContextSharedAccess(t *testing.T) {
	var gate sync.RWMutex

	gate.RLock()
	defer gate.RUnlock()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		time.Second,
	)
	defer cancel()

	release, err := acquireMaintenanceContext(
		ctx, &gate, true,
	)

	if err != nil {
		t.Fatal(err)
	}

	release()
	release()

	if gate.TryLock() {
		gate.Unlock()
		t.Fatal("original shared lock was released")
	}
}

func TestMaintenanceContextIdempotentRelease(t *testing.T) {
	var gate sync.RWMutex

	release, err := acquireMaintenanceContext(
		context.Background(),
		&gate,
		false,
	)

	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup

	for i := 0; i < 32; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()
			release()
		}()
	}

	wg.Wait()

	if !gate.TryLock() {
		t.Fatal("exclusive gate not released")
	}

	gate.Unlock()
}

func TestMaintenanceContextAcquireAfterContention(t *testing.T) {
	var gate sync.RWMutex

	gate.Lock()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		2*time.Second,
	)
	defer cancel()

	done := make(chan error, 1)

	go func() {
		release, err := acquireMaintenanceContext(
			ctx, &gate, false,
		)

		if err == nil {
			release()
		}

		done <- err
	}()

	gate.Unlock()

	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestMaintenanceContextGamingCancellation(t *testing.T) {
	var gate sync.RWMutex

	gate.Lock()
	defer gate.Unlock()

	controller := newAvailabilityController()

	ctx, releaseLease, admitted :=
		controller.BeginContext(context.Background())

	if !admitted {
		t.Fatal("execution not admitted")
	}

	defer releaseLease()

	done := make(chan error, 1)

	go func() {
		release, err := acquireMaintenanceContext(
			ctx, &gate, false,
		)

		if release != nil {
			release()
		}

		done <- err
	}()

	count, ok := controller.BlockAndCancel(
		availabilityGaming,
	)

	if !ok || count != 1 {
		t.Fatal("gaming cancellation failed")
	}

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected acquisition result: %v", err)
		}

	case <-time.After(time.Second):
		t.Fatal("maintenance wait ignored cancellation")
	}

	releaseLease()

	if controller.Snapshot().Active != 0 {
		t.Fatal("execution lease retained")
	}
}
