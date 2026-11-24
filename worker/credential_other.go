//go:build !windows

package main

import (
	"fmt"
	"os"
)

func loadCredential(path string) (string, error) {
	i, e := os.Stat(path)
	if e != nil {
		return "", e
	}
	if i.Mode().Perm()&0077 != 0 {
		return "", fmt.Errorf("credential permissions too broad")
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return "", e
	}
	if !validSecret(string(b)) {
		return "", fmt.Errorf("invalid stored credential")
	}
	return string(b), nil
}
func saveCredential(path, token string) error { return writeCredential(path, []byte(token)) }
