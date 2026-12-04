//go:build windows

package ipc

import (
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const maxProtectedKeySize = 16 * 1024

// Store a separate IPC key for each user/master/channel identity.
// No remote Worker credentials are read or reused by the Desktop.
func sessionKeyPath(master, channel string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	name, err := PipeName(strings.TrimRight(master, "/"), channel)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "InferionStable", "ipc", strings.TrimPrefix(name, pipeNamePrefix)+".dpapi"), nil
}

func protectedKeyTransform(data []byte, identity string, encrypt bool) ([]byte, error) {
	if len(data) == 0 || len(data) > maxProtectedKeySize {
		return nil, fmt.Errorf("invalid IPC key data")
	}
	entropy := []byte("Inferion IPC key v1:" + identity)
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	extra := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var out windows.DataBlob
	var err error
	if encrypt {
		err = windows.CryptProtectData(&in, nil, &extra, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, &extra, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	runtime.KeepAlive(data)
	runtime.KeepAlive(entropy)
	if out.Data != nil {
		defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	}
	if err != nil {
		return nil, fmt.Errorf("IPC DPAPI operation: %w", err)
	}
	if out.Data == nil || out.Size == 0 || out.Size > maxProtectedKeySize {
		return nil, fmt.Errorf("invalid DPAPI result")
	}
	raw := unsafe.Slice(out.Data, int(out.Size))
	result := append([]byte(nil), raw...)
	clear(raw)
	if !encrypt && len(result) != SessionKeySize {
		clear(result)
		return nil, fmt.Errorf("invalid decrypted IPC key size")
	}
	return result, nil
}

func loadProtectedKey(path, identity string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxProtectedKeySize {
		return nil, fmt.Errorf("invalid IPC key file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxProtectedKeySize+1))
	if err != nil {
		return nil, err
	}
	return protectedKeyTransform(data, identity, false)
}

func loadOrCreateProtectedKey(path, identity string) ([]byte, error) {
	key, err := loadProtectedKey(path, identity)
	if err == nil {
		return key, nil
	}
	// Never rotate or overwrite a key merely because it cannot be decrypted.
	if !os.IsNotExist(err) {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	key = make([]byte, SessionKeySize)
	defer clear(key)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	encrypted, err := protectedKeyTransform(key, identity, true)
	if err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".ipc-key-*.tmp")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if n, err := file.Write(encrypted); err != nil || n != len(encrypted) {
		return nil, fmt.Errorf("write protected IPC key failed: %v", err)
	}
	if err := file.Sync(); err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	src, err := windows.UTF16PtrFromString(file.Name())
	if err != nil {
		return nil, err
	}
	dst, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	// Atomic publish without REPLACE_EXISTING. Concurrent creation cannot overwrite a key.
	if err := windows.MoveFileEx(src, dst, 0); err != nil {
		if _, statErr := os.Lstat(path); statErr == nil {
			return loadProtectedKey(path, identity)
		}
		return nil, err
	}
	return append([]byte(nil), key...), nil
}

// LoadSessionKey is the read-only Desktop operation.
func LoadSessionKey(master, channel string) ([]byte, error) {
	path, err := sessionKeyPath(master, channel)
	if err != nil {
		return nil, err
	}
	return loadProtectedKey(path, filepath.Base(path))
}

// LoadOrCreateSessionKey is called only by the enrolled Worker at startup.
func LoadOrCreateSessionKey(master, channel string) ([]byte, error) {
	path, err := sessionKeyPath(master, channel)
	if err != nil {
		return nil, err
	}
	return loadOrCreateProtectedKey(path, filepath.Base(path))
}
