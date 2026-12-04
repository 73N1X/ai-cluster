//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const inferenceProcessGroupCleanupTimeout = 5 * time.Second

const inferenceProcessOutputCleanupTimeout = 5 * time.Second

// Native JOBOBJECT_BASIC_ACCOUNTING_INFORMATION layout.
//
// Four LARGE_INTEGER values followed by four DWORDs.
// Expected structure size: 48 bytes.
type inferenceWindowsJobAccounting struct {
	TotalUserTime             int64
	TotalKernelTime           int64
	ThisPeriodTotalUserTime   int64
	ThisPeriodTotalKernelTime int64

	TotalPageFaultCount      uint32
	TotalProcesses           uint32
	ActiveProcesses          uint32
	TotalTerminatedProcesses uint32
}

func inferenceWindowsActiveProcesses(
	job windows.Handle,
) (uint32, error) {

	var accounting inferenceWindowsJobAccounting

	if unsafe.Sizeof(accounting) != 48 {

		return 0, fmt.Errorf(
			"unexpected Windows Job Object accounting ABI",
		)
	}

	err := windows.QueryInformationJobObject(
		job,
		windows.JobObjectBasicAccountingInformation,
		uintptr(unsafe.Pointer(&accounting)),
		uint32(unsafe.Sizeof(accounting)),
		nil,
	)

	runtime.KeepAlive(&accounting)

	if err != nil {

		return 0, fmt.Errorf(
			"query inference Job Object accounting: %w",
			err,
		)
	}

	return accounting.ActiveProcesses, nil
}

// Retain the Job Object handle until the OS accounting
// reports zero active processes or verification fails.
//
// KILL_ON_JOB_CLOSE remains the fallback, not the
// primary evidence that the process tree terminated.
func stopInferenceWindowsJob(
	job windows.Handle,
) error {

	ctx, cancel := context.WithTimeout(
		context.Background(),
		inferenceProcessGroupCleanupTimeout,
	)

	defer cancel()

	verificationErr := confirmInferenceProcessGroupEmpty(
		ctx,

		func() error {

			if err := windows.TerminateJobObject(
				job, 1,
			); err != nil {

				return fmt.Errorf(
					"terminate inference Job Object: %w",
					err,
				)
			}

			return nil
		},

		func() (uint32, error) {

			return inferenceWindowsActiveProcesses(
				job,
			)
		},

		25*time.Millisecond,
	)

	// Always attempt fallback cleanup, even if querying
	// or explicit termination failed.
	closeErr := windows.CloseHandle(job)

	if closeErr != nil {

		closeErr = errors.Join(
			errInferenceProcessCleanupUnconfirmed,
			fmt.Errorf(
				"close inference Job Object: %w",
				closeErr,
			),
		)
	}

	return errors.Join(
		verificationErr,
		closeErr,
	)
}
