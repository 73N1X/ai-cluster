//go:build windows && amd64

package acquisition

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const ProviderTimeout = 5 * time.Second

type session struct {
	command *exec.Cmd
	input   io.WriteCloser
	output  io.ReadCloser
	scanner *bufio.Scanner
}

func openSession(
	executable string,
	args ...string,
) (*session, error) {

	command := exec.Command(executable, args...)

	command.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}
	command.Stderr = os.Stderr

	input, err := command.StdinPipe()

	if err != nil {
		return nil, err
	}

	output, err := command.StdoutPipe()

	if err != nil {
		input.Close()
		return nil, err
	}

	if err := command.Start(); err != nil {
		input.Close()
		output.Close()
		return nil, err
	}

	scanner := bufio.NewScanner(output)

	scanner.Buffer(
		make([]byte, 64*1024),
		1024*1024,
	)

	return &session{
		command: command,
		input:   input,
		output:  output,
		scanner: scanner,
	}, nil
}

func (s *session) abort() {

	if s == nil || s.command == nil {
		return
	}

	s.input.Close()
	s.output.Close()

	_ = s.command.Process.Kill()
	_ = s.command.Wait()

	s.command = nil
}

func (s *session) close() {

	if s == nil || s.command == nil {
		return
	}

	_ = s.input.Close()

	done := make(chan error, 1)

	go func() {
		done <- s.command.Wait()
	}()

	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()

	select {

	case <-done:

	case <-timer.C:
		_ = s.command.Process.Kill()
		<-done
	}

	s.command = nil
}

func (s *session) sample(output any) error {

	if s == nil || s.command == nil {
		return fmt.Errorf("provider session unavailable")
	}

	done := make(chan error, 1)

	go func() {

		if _, err := io.WriteString(
			s.input, "sample\n",
		); err != nil {

			done <- err
			return
		}

		if !s.scanner.Scan() {

			err := s.scanner.Err()

			if err == nil {
				err = io.EOF
			}

			done <- err
			return
		}

		done <- json.Unmarshal(
			s.scanner.Bytes(), output,
		)
	}()

	timer := time.NewTimer(ProviderTimeout)
	defer timer.Stop()

	select {

	case err := <-done:

		return err

	case <-timer.C:

		s.abort()

		// Ensure the decoding goroutine has finished.
		<-done

		return fmt.Errorf("native provider timeout")
	}
}

type Provider struct {
	executable string
	arguments  []string
	active     *session
	starts     int
	failures   int
}

func (p *Provider) Sample(
	output any,
) (time.Duration, error) {

	started := time.Now()

	if p.active == nil {

		p.starts++

		active, err := openSession(
			p.executable,
			p.arguments...,
		)

		if err != nil {

			p.failures++

			return time.Since(started), err
		}

		p.active = active
	}

	err := p.active.sample(output)

	if err != nil {

		p.failures++

		p.active.abort()
		p.active = nil
	}

	return time.Since(started), err
}

func (p *Provider) Close() {

	if p.active != nil {

		p.active.close()
		p.active = nil
	}
}

func NewProvider(
	executable string,
	arguments ...string,
) *Provider {

	return &Provider{
		executable: executable,
		arguments:  append([]string(nil), arguments...),
	}
}

func (p *Provider) Starts() int {
	return p.starts
}

func (p *Provider) Failures() int {
	return p.failures
}
