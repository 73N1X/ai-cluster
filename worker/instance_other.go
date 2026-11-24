//go:build !windows

package main

func acquireWorkerInstance(identity string) (func(), error) {
	return func() {}, nil
}
