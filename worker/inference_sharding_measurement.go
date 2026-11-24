package main

import (
	"ai-cluster/protocol"
	"fmt"
)

func measureCUDAInferenceShards(
	output *inferenceOutputBuffer,
	plan *protocol.InferenceShardPlan,
	devices []protocol.InferenceShardDevice,
) ([]protocol.InferenceShardMeasurement, error) {

	if output == nil {
		return nil, fmt.Errorf(
			"missing sharding process output",
		)
	}

	if err := protocol.ValidateInferenceShardInventory(
		plan, devices,
	); err != nil {
		return nil, err
	}

	text, truncated := output.Snapshot()

	if truncated {
		return nil, fmt.Errorf(
			"sharding startup output truncated",
		)
	}

	if err := validateShardedOffload(text); err != nil {
		return nil, err
	}

	layers, err := parseCUDAInferenceShardLayers(
		text, len(devices),
	)

	if err != nil {
		return nil, err
	}

	buffers, err := parseCUDAInferenceShardBuffers(
		text, len(devices),
	)

	if err != nil {
		return nil, err
	}

	measurements := make(
		[]protocol.InferenceShardMeasurement,
		0, len(devices),
	)

	for i, device := range devices {

		measurement :=
			protocol.InferenceShardMeasurement{
				GPUUUID:    device.GPUUUID,
				ResourceID: device.ResourceID,

				DeviceIndex: i,
				Layers:      layers[i],

				TotalBytes: device.TotalBytes,

				FreeBeforeBytes: device.FreeBytes,

				ModelBufferBytes: buffers[i].ModelBytes,

				KVBufferBytes: buffers[i].KVBytes,

				ComputeBufferBytes: buffers[i].ComputeBytes,
			}

		measurements = append(
			measurements, measurement,
		)
	}

	if err := protocol.ValidateInferenceShardMeasurements(
		plan, measurements,
	); err != nil {
		return nil, err
	}

	return measurements, nil
}
