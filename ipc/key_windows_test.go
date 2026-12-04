//go:build windows

package ipc

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestIPCProtectedKeyPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key.dpapi")
	const identity = "test-identity"
	if _, err := loadProtectedKey(path, identity); !os.IsNotExist(err) {
		t.Fatalf("expected missing key: %v", err)
	}
	a, err := loadOrCreateProtectedKey(path, identity)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(a)
	b, err := loadOrCreateProtectedKey(path, identity)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(b)
	if len(a) != SessionKeySize || !bytes.Equal(a, b) {
		t.Fatal("IPC key changed on restart")
	}
	encrypted, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encrypted, a) {
		t.Fatal("plaintext key on disk")
	}
	if _, err := loadProtectedKey(path, "different-identity"); err == nil {
		t.Fatal("wrong identity accepted")
	}
	if err := os.WriteFile(path, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadOrCreateProtectedKey(path, identity); err == nil {
		t.Fatal("corrupt key replaced")
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "corrupt" {
		t.Fatal("corrupt key overwritten")
	}
}
