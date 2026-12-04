//go:build windows

package main

import "os"

func main() {
	for _, identity := range []string{"https://clusternode.prestapp.xyz", "inferion-desktop-stable-local-ui", "https://clusternode.prestapp.xyz/dev", "inferion-desktop-dev-local-ui"} {
		release, err := acquireWorkerInstance(identity)
		if err != nil {
			os.Exit(1)
		}
		release()
	}
}
