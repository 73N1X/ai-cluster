package main

import (
	"context"
	"sync"
	"time"
)

const maintenanceAcquireInterval = 25 * time.Millisecond

// acquireMaintenanceContext waits without creating an
// abandoned goroutine when the caller is cancelled.
//
// All existing maintenance gate owners remain compatible.
func acquireMaintenanceContext(
	ctx context.Context,
	gate *sync.RWMutex,
	shared bool,
) (func(), error) {

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	acquire := gate.TryLock
	unlock := gate.Unlock

	if shared {
		acquire = gate.TryRLock
		unlock = gate.RUnlock
	}

	ticker := time.NewTicker(maintenanceAcquireInterval)
	defer ticker.Stop()

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		if acquire() {
			if err := ctx.Err(); err != nil {
				unlock()
				return nil, err
			}

			var once sync.Once

			return func() {
				once.Do(unlock)
			}, nil
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()

		case <-ticker.C:
		}
	}
}
