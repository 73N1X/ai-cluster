package main

import (
	"ai-cluster/ipc"
	"math"
	"sort"
	"time"
)

type networkCounterSample struct {
	ID   string
	Name string

	Physical bool

	Received    uint64
	Transmitted uint64

	ReceiveLinkBPS  uint64
	TransmitLinkBPS uint64

	At time.Time
}

func networkCounterRate(
	previous uint64,
	current uint64,
	elapsed time.Duration,
) *float64 {

	if current < previous ||
		elapsed <= 0 ||
		elapsed > 10*time.Second {

		return nil
	}

	rate := float64(current-previous) /
		elapsed.Seconds()

	if math.IsNaN(rate) ||
		math.IsInf(rate, 0) {

		return nil
	}

	return sensorPtr(rate)
}

func calculateNetworkSensors(
	previous map[string]networkCounterSample,
	current map[string]networkCounterSample,
) (
	[]ipc.NetworkInterfaceSensors,
	*float64,
	*float64,
) {

	interfaces := make(
		[]ipc.NetworkInterfaceSensors,
		0,
		len(current),
	)

	var received, transmitted float64

	physicalCount := 0
	receiveCount := 0
	transmitCount := 0

	for id, sample := range current {

		entry := ipc.NetworkInterfaceSensors{
			ID:   id,
			Name: sample.Name,

			Physical: sample.Physical,

			ReceiveLinkBPS:  sample.ReceiveLinkBPS,
			TransmitLinkBPS: sample.TransmitLinkBPS,
		}

		if old, ok := previous[id]; ok {

			elapsed := sample.At.Sub(old.At)

			entry.ReceiveBytesPerSecond =
				networkCounterRate(
					old.Received,
					sample.Received,
					elapsed,
				)

			entry.TransmitBytesPerSecond =
				networkCounterRate(
					old.Transmitted,
					sample.Transmitted,
					elapsed,
				)
		}

		if sample.Physical {

			physicalCount++

			if entry.ReceiveBytesPerSecond != nil {

				received +=
					*entry.ReceiveBytesPerSecond

				receiveCount++
			}

			if entry.TransmitBytesPerSecond != nil {

				transmitted +=
					*entry.TransmitBytesPerSecond

				transmitCount++
			}
		}

		interfaces = append(interfaces, entry)
	}

	sort.Slice(interfaces, func(i, j int) bool {

		if interfaces[i].Physical != interfaces[j].Physical {
			return interfaces[i].Physical
		}

		return interfaces[i].ID < interfaces[j].ID
	})

	var rx, tx *float64

	if physicalCount > 0 &&
		receiveCount == physicalCount {

		rx = sensorPtr(received)
	}

	if physicalCount > 0 &&
		transmitCount == physicalCount {

		tx = sensorPtr(transmitted)
	}

	return interfaces, rx, tx
}
