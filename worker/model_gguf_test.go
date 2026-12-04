package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestGGUFHeaderValidation(t *testing.T) {
	raw := make([]byte, 24)

	copy(raw[:4], []byte("GGUF"))

	binary.LittleEndian.PutUint32(
		raw[4:8], 3,
	)

	binary.LittleEndian.PutUint64(
		raw[8:16], 339,
	)

	binary.LittleEndian.PutUint64(
		raw[16:24], 32,
	)

	path := filepath.Join(
		t.TempDir(),
		"model.gguf",
	)

	if err := os.WriteFile(
		path, raw, 0600,
	); err != nil {
		t.Fatal(err)
	}

	header, err := readGGUFHeader(path)

	if err != nil {
		t.Fatal(err)
	}

	if header.Version != 3 ||
		header.TensorCount != 339 ||
		header.MetadataCount != 32 {
		t.Fatal("Invalid parsed GGUF header")
	}

	t.Log("GGUF v3 header parsed successfully")

	cases := map[string]func([]byte) []byte{

		"invalid magic": func(b []byte) []byte {
			copy(b[:4], []byte("FAIL"))
			return b
		},

		"unsupported version": func(b []byte) []byte {
			binary.LittleEndian.PutUint32(
				b[4:8], 99,
			)
			return b
		},

		"zero tensors": func(b []byte) []byte {
			binary.LittleEndian.PutUint64(
				b[8:16], 0,
			)
			return b
		},

		"excessive metadata": func(b []byte) []byte {
			binary.LittleEndian.PutUint64(
				b[16:24], 10_000_000,
			)
			return b
		},

		"truncated header": func(b []byte) []byte {
			return b[:12]
		},
	}

	for name, modify := range cases {
		t.Run(name, func(t *testing.T) {
			data := append([]byte(nil), raw...)

			data = modify(data)

			if err := os.WriteFile(
				path, data, 0600,
			); err != nil {
				t.Fatal(err)
			}

			if _, err := readGGUFHeader(path); err == nil {
				t.Fatal("Invalid GGUF header accepted")
			}
		})
	}
}
