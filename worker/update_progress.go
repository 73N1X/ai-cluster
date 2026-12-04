package main

import (
	"context"
	"io"
	"log"
	"sync/atomic"
	"time"
)

type updateProgress struct {
	source       io.Reader
	total        int64
	received     atomic.Int64
	lastActivity atomic.Int64
}

func (p *updateProgress) Read(b []byte) (int, error) {
	n, err := p.source.Read(b)

	if n > 0 {
		p.received.Add(int64(n))
		p.lastActivity.Store(time.Now().UnixNano())
	}

	return n, err
}

func monitorUpdateDownload(
	ctx context.Context,
	cancel context.CancelFunc,
	source io.Reader,
	total int64,
	offset int64,
) *updateProgress {

	p := &updateProgress{
		source: source,
		total:  total,
	}

	p.received.Store(offset)

	started := time.Now()
	p.lastActivity.Store(started.UnixNano())

	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()

		nextReport := started.Add(5 * time.Second)

		for {
			select {
			case <-ctx.Done():
				return

			case now := <-ticker.C:
				last := time.Unix(
					0,
					p.lastActivity.Load(),
				)

				if now.Sub(last) >= 30*time.Second {
					log.Print("Update download stalled; cancelling")
					cancel()
					return
				}

				if !now.Before(nextReport) {
					received := p.received.Load()

					percent := float64(received) *
						100 / float64(p.total)

					speed := float64(received-offset) /
						now.Sub(started).Seconds() /
						1024

					log.Printf(
						"Update download: %.1f%% | %.2f/%.2f MiB | %.1f KiB/s",
						percent,
						float64(received)/1048576,
						float64(p.total)/1048576,
						speed,
					)

					nextReport = now.Add(5 * time.Second)
				}
			}
		}
	}()

	return p
}
