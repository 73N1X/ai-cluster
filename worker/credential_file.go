package main

import (
	"os"
	"path/filepath"
)

func writeCredential(path string, data []byte) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".credential-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(data); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}
