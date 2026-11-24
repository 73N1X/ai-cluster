package main

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

type blob struct {
	Size uint32
	Data *byte
}

var crypt = syscall.NewLazyDLL("crypt32.dll")
var kernel = syscall.NewLazyDLL("kernel32.dll")

func dpapi(data []byte, protect bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("empty credential")
	}
	in := blob{uint32(len(data)), &data[0]}
	var out blob
	name := "CryptUnprotectData"
	if protect {
		name = "CryptProtectData"
	}
	r, _, e := crypt.NewProc(name).Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out)))
	runtime.KeepAlive(data)
	if r == 0 {
		return nil, e
	}
	defer kernel.NewProc("LocalFree").Call(uintptr(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, int(out.Size))...), nil
}
func loadCredential(path string) (string, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return "", e
	}
	b, e = dpapi(b, false)
	if e != nil {
		return "", e
	}
	if !validSecret(string(b)) {
		return "", fmt.Errorf("invalid stored credential")
	}
	return string(b), nil
}
func saveCredential(path, token string) error {
	b, e := dpapi([]byte(token), true)
	if e != nil {
		return e
	}
	return writeCredential(path, b)
}
