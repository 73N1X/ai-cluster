package main

import (
	"ai-cluster/protocol"
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"time"
)

const (
	benchmarkPort    = "17400"
	benchmarkSize    = 8 * 1024 * 1024
	benchmarkTimeout = 60 * time.Second
	benchmarkMagic   = "ACB1"
)

func sendBenchmarkData(w io.Writer) error {
	data := make([]byte, 64*1024)

	for i := range data {
		data[i] = byte(i % 251)
	}

	remaining := benchmarkSize

	for remaining > 0 {
		size := min(remaining, len(data))

		n, err := w.Write(data[:size])
		remaining -= n

		if err != nil {
			return err
		}

		if n == 0 {
			return io.ErrShortWrite
		}
	}

	return nil
}

func receiveBenchmarkData(r io.Reader) error {
	_, err := io.CopyN(io.Discard, r, benchmarkSize)
	return err
}

func handleBenchmarkConnection(conn net.Conn) error {
	if err := conn.SetDeadline(
		time.Now().Add(benchmarkTimeout),
	); err != nil {
		return err
	}

	header := make([]byte, 5)

	if _, err := io.ReadFull(conn, header); err != nil {
		return err
	}

	if !bytes.Equal(header[:4], []byte(benchmarkMagic)) {
		return fmt.Errorf("invalid benchmark protocol")
	}

	switch header[4] {
	case 'U':
		if err := receiveBenchmarkData(conn); err != nil {
			return err
		}

		_, err := conn.Write([]byte{'K'})
		return err

	case 'D':
		return sendBenchmarkData(conn)

	default:
		return fmt.Errorf("invalid benchmark operation")
	}
}

func (n *NetworkManager) runBenchmarkServer(
	ctx context.Context,
) {
	listener, err := n.server.Listen(
		"tcp",
		net.JoinHostPort(n.Address, benchmarkPort),
	)

	if err != nil {
		log.Printf("Benchmark listener failed: %v", err)
		return
	}

	defer listener.Close()

	setBenchmarkReady(true)
	defer setBenchmarkReady(false)

	stop := context.AfterFunc(ctx, func() {
		listener.Close()
	})
	defer stop()

	log.Printf(
		"Benchmark server listening: %s:%s",
		n.Address, benchmarkPort,
	)

	for ctx.Err() == nil {
		conn, err := listener.Accept()

		if err != nil {
			if ctx.Err() == nil {
				log.Printf("Benchmark accept: %v", err)
			}
			return
		}

		cancelConnection := context.AfterFunc(ctx, func() {
			conn.Close()
		})

		err = handleBenchmarkConnection(conn)

		cancelConnection()
		conn.Close()

		if err != nil && ctx.Err() == nil {
			log.Printf("Benchmark connection: %v", err)
		}

		// Limit consecutive benchmark requests.
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

func (n *NetworkManager) measureThroughput(
	ctx context.Context,
	address string,
	upload bool,
) (protocol.TransferMeasurement, error) {
	ctx, cancel := context.WithTimeout(
		ctx, benchmarkTimeout,
	)
	defer cancel()

	started := time.Now()

	failure := func(err error) (
		protocol.TransferMeasurement, error,
	) {
		return buildTransferMeasurement(
			0, started, err,
		), err
	}

	conn, err := n.server.Dial(
		ctx,
		"tcp",
		net.JoinHostPort(address, benchmarkPort),
	)

	if err != nil {
		return failure(err)
	}

	defer conn.Close()

	stop := context.AfterFunc(ctx, func() {
		conn.Close()
	})
	defer stop()

	deadline, _ := ctx.Deadline()

	if err := conn.SetDeadline(deadline); err != nil {
		return failure(err)
	}

	operation := byte('D')

	if upload {
		operation = 'U'
	}

	started = time.Now()

	if _, err := conn.Write(
		append([]byte(benchmarkMagic), operation),
	); err != nil {
		return failure(err)
	}

	var transferred int64

	if upload {
		counter := &benchmarkCountingWriter{
			writer: conn,
		}

		err = sendBenchmarkData(counter)
		transferred = counter.bytes

		if err == nil {
			ack := make([]byte, 1)

			_, err = io.ReadFull(conn, ack)

			if err == nil && ack[0] != 'K' {
				err = fmt.Errorf(
					"invalid benchmark acknowledgement",
				)
			}
		}
	} else {
		counter := &benchmarkCountingReader{
			reader: conn,
		}

		err = receiveBenchmarkData(counter)
		transferred = counter.bytes
	}

	return buildTransferMeasurement(
		transferred, started, err,
	), err
}
