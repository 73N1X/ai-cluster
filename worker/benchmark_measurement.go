package main

import (
	"ai-cluster/protocol"
	"io"
	"time"
)

type benchmarkCountingWriter struct {
	writer io.Writer
	bytes  int64
}

func (w *benchmarkCountingWriter) Write(p []byte) (int, error) {
	n, err := w.writer.Write(p)
	w.bytes += int64(n)
	return n, err
}

type benchmarkCountingReader struct {
	reader io.Reader
	bytes  int64
}

func (r *benchmarkCountingReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.bytes += int64(n)
	return n, err
}

func buildTransferMeasurement(
	bytes int64,
	started time.Time,
	err error,
) protocol.TransferMeasurement {
	elapsed := time.Since(started)

	result := protocol.TransferMeasurement{
		Bytes:      bytes,
		DurationMS: elapsed.Milliseconds(),
		Completed:  err == nil && bytes == benchmarkSize,
	}

	if elapsed > 0 {
		result.Mbps = float64(bytes) * 8 /
			elapsed.Seconds() / 1000000
	}

	if err != nil {
		result.Error = err.Error()

		if len(result.Error) > 512 {
			result.Error = result.Error[:512]
		}
	}

	return result
}
