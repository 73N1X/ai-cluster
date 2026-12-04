package main

import (
	"sync"
)

const inferenceOutputLimit = 128 * 1024
const inferenceShardingOutputLimit = 2 * 1024 * 1024

type inferenceOutputBuffer struct {
	mu sync.Mutex

	data  []byte
	limit int

	truncated bool
}

func newInferenceOutputBuffer(
	limit int,
) *inferenceOutputBuffer {

	if limit <= 0 ||
		limit > inferenceShardingOutputLimit {
		limit = inferenceOutputLimit
	}

	return &inferenceOutputBuffer{
		limit: limit,
	}
}

func (b *inferenceOutputBuffer) Write(
	data []byte,
) (int, error) {

	b.mu.Lock()
	defer b.mu.Unlock()

	original := len(data)

	if len(data) >= b.limit {
		b.data = append(
			b.data[:0],
			data[len(data)-b.limit:]...,
		)

		b.truncated = true

		return original, nil
	}

	overflow := len(b.data) +
		len(data) - b.limit

	if overflow > 0 {
		copy(
			b.data,
			b.data[overflow:],
		)

		b.data = b.data[:len(b.data)-overflow]

		b.truncated = true
	}

	b.data = append(b.data, data...)

	return original, nil
}

func (b *inferenceOutputBuffer) Snapshot() (
	string, bool,
) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return string(b.data), b.truncated
}
