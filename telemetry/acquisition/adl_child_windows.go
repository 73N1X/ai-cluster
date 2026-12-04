//go:build windows && amd64

package acquisition

import (
	"ai-cluster/telemetry/adl"
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
)

func RunADLChild() error {

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	provider, err := adl.Open()

	if err != nil {
		return err
	}

	defer provider.Close()

	scanner := bufio.NewScanner(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)

	for scanner.Scan() {

		if scanner.Text() != "sample" {
			return fmt.Errorf("unsupported request")
		}

		if err := encoder.Encode(
			provider.Sample(),
		); err != nil {

			return err
		}
	}

	return scanner.Err()
}
