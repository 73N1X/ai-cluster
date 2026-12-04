package main

import (
	"testing"
	"time"
)

func TestLiveNetworkCounterRate(t *testing.T) {

	rate := networkCounterRate(
		100,
		2100,
		2*time.Second,
	)

	if rate == nil || *rate != 1000 {
		t.Fatal("incorrect byte rate")
	}

	zero := networkCounterRate(
		100,
		100,
		time.Second,
	)

	if zero == nil || *zero != 0 {
		t.Fatal("valid zero discarded")
	}
}

func TestLiveNetworkCounterInvalidIntervals(
	t *testing.T,
) {

	if networkCounterRate(
		1000, 100, time.Second,
	) != nil {

		t.Fatal("counter reset produced rate")
	}

	if networkCounterRate(
		100, 1000, 0,
	) != nil {

		t.Fatal("zero interval produced rate")
	}

	if networkCounterRate(
		100, 1000, time.Minute,
	) != nil {

		t.Fatal("expired counter produced rate")
	}
}

func TestLiveNetworkPhysicalAggregation(
	t *testing.T,
) {

	now := time.Now()

	previous := map[string]networkCounterSample{
		"physical": {
			Physical: true,
			At:       now,
		},
		"virtual": {
			Physical: false,
			At:       now,
		},
	}

	current := map[string]networkCounterSample{
		"physical": {
			Physical:    true,
			Received:    8000,
			Transmitted: 4000,
			At:          now.Add(time.Second),
		},
		"virtual": {
			Physical:    false,
			Received:    8000,
			Transmitted: 4000,
			At:          now.Add(time.Second),
		},
	}

	interfaces, rx, tx :=
		calculateNetworkSensors(
			previous,
			current,
		)

	if len(interfaces) != 2 {
		t.Fatal("missing interface telemetry")
	}

	if rx == nil || *rx != 8000 ||
		tx == nil || *tx != 4000 {

		t.Fatal("virtual traffic double counted")
	}
}

func TestLiveNetworkNewAdapterUnknownRate(
	t *testing.T,
) {

	current := map[string]networkCounterSample{
		"new": {
			Physical:    true,
			Received:    999999,
			Transmitted: 999999,
			At:          time.Now(),
		},
	}

	interfaces, rx, tx :=
		calculateNetworkSensors(
			nil,
			current,
		)

	if len(interfaces) != 1 ||
		rx != nil ||
		tx != nil {

		t.Fatal("new adapter fabricated traffic")
	}
}
