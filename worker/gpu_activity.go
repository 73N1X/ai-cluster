package main

import (
	"ai-cluster/ipc"
	"math"
	"strconv"
	"strings"
	"time"
)

type gpuEngineReading struct {
	Instance    string
	Utilization float64
}

func parseGPUEngineInstance(
	instance string,
) (uint32, string, bool) {

	instance = strings.ToLower(instance)

	if !strings.HasPrefix(instance, "pid_") {
		return 0, "", false
	}

	remainder := strings.TrimPrefix(
		instance, "pid_",
	)

	separator := strings.IndexByte(
		remainder, '_',
	)

	if separator <= 0 {
		return 0, "", false
	}

	pid, err := strconv.ParseUint(
		remainder[:separator], 10, 32,
	)

	if err != nil {
		return 0, "", false
	}

	engine := remainder[separator+1:]

	if !strings.HasPrefix(engine, "luid_") ||
		!strings.Contains(engine, "_phys_") ||
		!strings.Contains(engine, "_eng_") ||
		!strings.Contains(engine, "_engtype_") {

		return 0, "", false
	}

	// PDH can append an instance suffix.
	if index := strings.LastIndexByte(
		engine, '#',
	); index >= 0 {

		engine = engine[:index]
	}

	return uint32(pid), engine, true
}

func workerProcessTree(
	root uint32,
	parents map[uint32]uint32,
) map[uint32]bool {

	owned := map[uint32]bool{
		root: true,
	}

	// Build a tree without depending on executable names.
	children := make(map[uint32][]uint32)

	for pid, parent := range parents {

		if pid != parent {
			children[parent] = append(
				children[parent], pid,
			)
		}
	}

	queue := []uint32{root}

	for len(queue) != 0 {

		pid := queue[0]
		queue = queue[1:]

		for _, child := range children[pid] {

			if !owned[child] {

				owned[child] = true
				queue = append(queue, child)
			}
		}
	}

	return owned
}

func summarizeGPUActivity(
	readings []gpuEngineReading,
	owned map[uint32]bool,
	known map[uint32]uint32,
	now time.Time,
) *ipc.GPUActivitySnapshot {

	if owned == nil || known == nil {
		return nil
	}

	external := make(map[string]float64)
	worker := make(map[string]float64)

	externalPIDs := make(map[uint32]bool)

	valid := 0

	for _, reading := range readings {

		pid, engine, ok :=
			parseGPUEngineInstance(reading.Instance)

		value := reading.Utilization

		if !ok ||
			math.IsNaN(value) ||
			math.IsInf(value, 0) ||
			value < 0 ||
			value > 100.5 {

			continue
		}

		value = math.Min(value, 100)

		// Ignore stale PDH instances for processes
		// that disappeared before enumeration.
		if pid != 0 {

			if _, exists := known[pid]; !exists {
				continue
			}
		}

		valid++

		if owned[pid] {

			worker[engine] += value

		} else {

			external[engine] += value

			if value >= 5 {
				externalPIDs[pid] = true
			}
		}
	}

	if valid == 0 {
		return nil
	}

	// Sum process activity on the same engine.
	// Use the busiest engine across all adapters.
	// Never sum unrelated GPU engines into >100%.
	busiest := func(
		values map[string]float64,
	) float64 {

		maximum := 0.0

		for _, value := range values {
			maximum = math.Max(maximum, value)
		}

		return math.Min(maximum, 100)
	}

	return &ipc.GPUActivitySnapshot{
		Source:     "Windows GPU Engine",
		MeasuredAt: now.UTC().Format(time.RFC3339Nano),

		ExternalBusyPct: sensorPtr(busiest(external)),

		WorkerBusyPct: sensorPtr(busiest(worker)),

		ExternalProcesses: len(externalPIDs),

		AttributionAvailable: true,
	}
}

type gpuActivityDebounce struct {
	consecutive int
	lastSample  time.Time
	lastSignal  policySignal
}

func (d *gpuActivityDebounce) observe(
	activity *ipc.GPUActivitySnapshot,
	threshold float64,
	now time.Time,
) policySignal {

	if activity == nil ||
		!activity.AttributionAvailable ||
		activity.ExternalBusyPct == nil ||
		!sensorFresh(activity.MeasuredAt, now) {

		*d = gpuActivityDebounce{}

		return policyUnknown
	}

	measured, err := time.Parse(
		time.RFC3339Nano,
		activity.MeasuredAt,
	)

	if err != nil {

		*d = gpuActivityDebounce{}

		return policyUnknown
	}

	// Repeated reads of the same cached sample must
	// never advance the sustained activity counter.
	if measured.Equal(d.lastSample) {
		return d.lastSignal
	}

	if !d.lastSample.IsZero() {

		interval := measured.Sub(d.lastSample)

		if interval <= 0 {
			return policyUnknown
		}

		if interval > 3*time.Second {
			d.consecutive = 0
		}
	}

	d.lastSample = measured

	if *activity.ExternalBusyPct >= threshold {

		d.consecutive++

		if d.consecutive >= 3 {
			d.lastSignal = policyActive
		} else {
			d.lastSignal = policyUnknown
		}

	} else {

		d.consecutive = 0
		d.lastSignal = policyClear
	}

	return d.lastSignal
}
