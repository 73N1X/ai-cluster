//go:build windows && amd64

package main

import (
	"ai-cluster/telemetry/acquisition"
	"fmt"
	"os"
)

const adlInternalProviderArgument = "--internal-adl-provider"

func init() {

	if len(os.Args) != 2 ||
		os.Args[1] != adlInternalProviderArgument {

		return
	}

	if err := acquisition.RunADLChild(); err != nil {

		fmt.Fprintln(
			os.Stderr,
			"[ADL]",
			err,
		)

		os.Exit(2)
	}

	os.Exit(0)
}
