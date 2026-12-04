//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const inferenceJobListAttribute uintptr = 0x0002000D

type supervisedInferenceProcess struct {
	job     windows.Handle
	process windows.Handle

	PID uint32

	done chan struct{}

	exitCode uint32
	waitErr  error

	closeOnce sync.Once

	stopDone chan struct{}
	stopErr  error
}

func inferenceWindowsEnvironment(
	environment []string,
) ([]uint16, error) {

	entries := append(
		[]string(nil), environment...,
	)

	sort.Slice(entries, func(i, j int) bool {
		return strings.ToUpper(entries[i]) <
			strings.ToUpper(entries[j])
	})

	block := make([]uint16, 0)

	for _, entry := range entries {
		if strings.ContainsRune(entry, 0) ||
			!strings.Contains(entry, "=") {
			return nil, fmt.Errorf(
				"invalid process environment",
			)
		}

		block = append(
			block,
			utf16.Encode([]rune(entry))...,
		)

		block = append(block, 0)
	}

	if len(block) == 0 {
		block = append(block, 0)
	}

	block = append(block, 0)

	return block, nil
}

func startSupervisedInferenceProcess(
	ctx context.Context,
	executable string,
	directory string,
	args []string,
	environment []string,
	output io.Writer,
) (*supervisedInferenceProcess, error) {

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if !filepath.IsAbs(executable) ||
		!filepath.IsAbs(directory) {
		return nil, fmt.Errorf(
			"absolute process paths required",
		)
	}

	if output == nil {
		output = io.Discard
	}

	job, err := windows.CreateJobObject(
		nil, nil,
	)

	if err != nil {
		return nil, fmt.Errorf(
			"create inference job object: %w", err,
		)
	}

	transferred := false

	defer func() {
		if !transferred {
			windows.CloseHandle(job)
		}
	}()

	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}

	limits.BasicLimitInformation.LimitFlags =
		windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE

	_, err = windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)),
		uint32(unsafe.Sizeof(limits)),
	)

	runtime.KeepAlive(&limits)

	if err != nil {
		return nil, fmt.Errorf(
			"configure inference job object: %w", err,
		)
	}

	security := windows.SecurityAttributes{
		Length: uint32(
			unsafe.Sizeof(
				windows.SecurityAttributes{},
			),
		),
		InheritHandle: 1,
	}

	var readHandle windows.Handle
	var writeHandle windows.Handle

	if err := windows.CreatePipe(
		&readHandle,
		&writeHandle,
		&security,
		0,
	); err != nil {
		return nil, err
	}

	defer func() {
		if readHandle != 0 {
			windows.CloseHandle(readHandle)
		}

		if writeHandle != 0 {
			windows.CloseHandle(writeHandle)
		}
	}()

	if err := windows.SetHandleInformation(
		readHandle,
		windows.HANDLE_FLAG_INHERIT,
		0,
	); err != nil {
		return nil, err
	}

	nullName, err := windows.UTF16PtrFromString(
		"NUL",
	)

	if err != nil {
		return nil, err
	}

	input, err := windows.CreateFile(
		nullName,
		windows.GENERIC_READ,
		windows.FILE_SHARE_READ|
			windows.FILE_SHARE_WRITE,
		&security,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)

	if err != nil {
		return nil, err
	}

	defer windows.CloseHandle(input)

	attributes, err :=
		windows.NewProcThreadAttributeList(2)

	if err != nil {
		return nil, err
	}

	jobs := []windows.Handle{job}

	handles := []windows.Handle{
		input,
		writeHandle,
	}

	defer func() {
		attributes.Delete()
		runtime.KeepAlive(jobs)
		runtime.KeepAlive(handles)
	}()

	if err := attributes.Update(
		inferenceJobListAttribute,
		unsafe.Pointer(&jobs[0]),
		uintptr(len(jobs))*
			unsafe.Sizeof(jobs[0]),
	); err != nil {
		return nil, fmt.Errorf(
			"creation-time job assignment unavailable: %w",
			err,
		)
	}

	if err := attributes.Update(
		windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST,
		unsafe.Pointer(&handles[0]),
		uintptr(len(handles))*
			unsafe.Sizeof(handles[0]),
	); err != nil {
		return nil, err
	}

	application, err :=
		windows.UTF16PtrFromString(executable)

	if err != nil {
		return nil, err
	}

	command := windows.ComposeCommandLine(
		append([]string{executable}, args...),
	)

	commandLine, err :=
		windows.UTF16FromString(command)

	if err != nil {
		return nil, err
	}

	workingDirectory, err :=
		windows.UTF16PtrFromString(directory)

	if err != nil {
		return nil, err
	}

	env, err := inferenceWindowsEnvironment(
		environment,
	)

	if err != nil {
		return nil, err
	}

	startup := windows.StartupInfoEx{}

	startup.Cb = uint32(
		unsafe.Sizeof(startup),
	)

	startup.Flags = windows.STARTF_USESTDHANDLES

	startup.StdInput = input
	startup.StdOutput = writeHandle
	startup.StdErr = writeHandle

	startup.ProcThreadAttributeList =
		attributes.List()

	var processInfo windows.ProcessInformation

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	err = windows.CreateProcess(
		application,
		&commandLine[0],
		nil,
		nil,
		true,
		windows.EXTENDED_STARTUPINFO_PRESENT|
			windows.CREATE_UNICODE_ENVIRONMENT|
			windows.CREATE_NO_WINDOW,
		&env[0],
		workingDirectory,
		&startup.StartupInfo,
		&processInfo,
	)

	runtime.KeepAlive(commandLine)
	runtime.KeepAlive(env)

	if err != nil {
		return nil, fmt.Errorf(
			"start supervised inference process: %w",
			err,
		)
	}

	windows.CloseHandle(processInfo.Thread)

	windows.CloseHandle(writeHandle)
	writeHandle = 0

	reader := os.NewFile(
		uintptr(readHandle),
		"inference-output",
	)

	readHandle = 0

	process := &supervisedInferenceProcess{
		job:     job,
		process: processInfo.Process,
		PID:     processInfo.ProcessId,

		done:     make(chan struct{}),
		stopDone: make(chan struct{}),
	}

	transferred = true

	outputDone := make(chan struct{})

	go func() {
		defer close(outputDone)
		defer reader.Close()

		_, _ = io.Copy(
			output, reader,
		)
	}()

	go func() {

		// Do not wait forever for a root process after
		// the stop operation has already failed.
		for {

			event, err := windows.WaitForSingleObject(
				process.process,
				250,
			)

			if err != nil {

				process.waitErr = err
				break
			}

			if event == windows.WAIT_OBJECT_0 {

				process.waitErr =
					windows.GetExitCodeProcess(
						process.process,
						&process.exitCode,
					)

				break
			}

			if event != uint32(windows.WAIT_TIMEOUT) {

				process.waitErr = fmt.Errorf(
					"unexpected process wait result: %d",
					event,
				)

				break
			}

			select {

			case <-process.stopDone:

				// Recheck the root handle once after
				// completed group termination.
				finalEvent, finalErr :=
					windows.WaitForSingleObject(
						process.process,
						1000,
					)

				if finalErr != nil {

					process.waitErr = finalErr

				} else if finalEvent != windows.WAIT_OBJECT_0 {

					process.waitErr = errors.Join(
						errInferenceProcessCleanupUnconfirmed,
						fmt.Errorf(
							"root process remains unconfirmed: %d",
							finalEvent,
						),
					)

				} else {

					process.waitErr =
						windows.GetExitCodeProcess(
							process.process,
							&process.exitCode,
						)
				}

				goto rootWaitFinished

			default:
			}
		}

	rootWaitFinished:

		// This also handles descendants that outlive
		// the original root process.
		process.stop()

		process.waitErr = errors.Join(
			process.waitErr,
			process.stopErr,
		)

		if err := windows.CloseHandle(
			process.process,
		); err != nil {

			process.waitErr = errors.Join(
				process.waitErr,
				errInferenceProcessCleanupUnconfirmed,
				fmt.Errorf(
					"close inference process handle: %w",
					err,
				),
			)
		}

		// A blocked output pipe must not deadlock the
		// supervisor indefinitely.
		outputTimer := time.NewTimer(
			inferenceProcessOutputCleanupTimeout,
		)

		defer outputTimer.Stop()

		select {

		case <-outputDone:

		case <-outputTimer.C:

			process.waitErr = errors.Join(
				process.waitErr,
				errInferenceProcessCleanupUnconfirmed,
				fmt.Errorf(
					"inference output drain timed out",
				),
			)

			// Cleanup may still be running. Never
			// report success in this branch.
			go func() {
				_ = reader.Close()
			}()
		}

		close(process.done)
	}()

	go func() {
		select {
		case <-ctx.Done():
			process.stop()

		case <-process.done:
		}
	}()

	return process, nil
}

func (p *supervisedInferenceProcess) stop() {

	p.closeOnce.Do(func() {

		defer close(p.stopDone)

		p.stopErr = stopInferenceWindowsJob(
			p.job,
		)
	})
}

func (p *supervisedInferenceProcess) Done() <-chan struct{} {
	return p.done
}

func (p *supervisedInferenceProcess) Stop() {
	p.stop()
}

func (p *supervisedInferenceProcess) Wait() (
	uint32, error,
) {
	<-p.done

	return p.exitCode, p.waitErr
}
