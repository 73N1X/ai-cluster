//go:build !windows

package main

import (
	"context"
	"fmt"
	"io"
)

type supervisedInferenceProcess struct {
	PID uint32
}

func startSupervisedInferenceProcess(
	ctx context.Context,
	executable string,
	directory string,
	args []string,
	environment []string,
	output io.Writer,
) (*supervisedInferenceProcess, error) {

	return nil, fmt.Errorf(
		"native inference process supervisor unavailable on this platform",
	)
}

func (p *supervisedInferenceProcess) Done() <-chan struct{} {
	done := make(chan struct{})
	close(done)

	return done
}

func (p *supervisedInferenceProcess) Stop() {}

func (p *supervisedInferenceProcess) Wait() (
	uint32, error,
) {
	return 0, fmt.Errorf(
		"inference process unavailable",
	)
}
