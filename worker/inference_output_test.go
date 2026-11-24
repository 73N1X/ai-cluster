package main

import (
	"strings"
	"sync"
	"testing"
)

func TestInferenceOutputBuffer(t *testing.T) {
	buffer := newInferenceOutputBuffer(8)

	buffer.Write([]byte("123456"))
	buffer.Write([]byte("7890"))

	output, truncated := buffer.Snapshot()

	if output != "34567890" || !truncated {
		t.Fatal(
			"Invalid bounded output:",
			output,
			truncated,
		)
	}

	buffer.Write(
		[]byte("abcdefghijkl"),
	)

	output, truncated = buffer.Snapshot()

	if output != "efghijkl" || !truncated {
		t.Fatal(
			"Invalid oversized output handling",
		)
	}
}

func TestConcurrentInferenceOutput(t *testing.T) {
	buffer := newInferenceOutputBuffer(1024)

	var workers sync.WaitGroup

	for i := 0; i < 8; i++ {
		workers.Add(1)

		go func() {
			defer workers.Done()

			for j := 0; j < 100; j++ {
				buffer.Write(
					[]byte(strings.Repeat("a", 32)),
				)

				buffer.Snapshot()
			}
		}()
	}

	workers.Wait()

	output, truncated := buffer.Snapshot()

	if len(output) != 1024 || !truncated {
		t.Fatal(
			"Concurrent output exceeded limits",
		)
	}

	t.Log("Concurrent diagnostic buffer verified")
}
