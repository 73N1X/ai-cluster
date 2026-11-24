package main

import (
	"ai-cluster/protocol"
	"context"
	"log"
	"os"
	"time"
)

func runNetworkService(
	ctx context.Context,
	master string,
	token string,
	node protocol.Node,
	dir string,
) {
	for ctx.Err() == nil {

		log.Print("Initializing integrated private network")

		network, err := startNetwork(
			ctx, master, token, node, dir,
		)

		if err != nil {
			if ctx.Err() != nil {
				return
			}

			log.Printf(
				"Private network unavailable: %v",
				err,
			)

			timer := time.NewTimer(15 * time.Second)

			select {
			case <-ctx.Done():
				timer.Stop()
				return

			case <-timer.C:
			}

			continue
		}

		log.Printf(
			"Private network connected: %s",
			network.Address,
		)

		if ready := os.Getenv("AI_CLUSTER_UPDATE_READY"); ready != "" {
			if err := os.WriteFile(
				ready, []byte(Version), 0600,
			); err != nil {
				log.Printf("Update readiness error: %v", err)
			}
		}

		benchmarkDone := make(chan struct{})

		go func() {
			defer close(benchmarkDone)
			network.runBenchmarkServer(ctx)
		}()

		go network.runDiagnostics(ctx)

		if benchmarkEnabled {
			go network.runThroughputBenchmarks(ctx)
		}

		<-ctx.Done()
		<-benchmarkDone

		if err := network.Close(); err != nil {
			log.Printf("Private network shutdown: %v", err)
		}

		return
	}
}
