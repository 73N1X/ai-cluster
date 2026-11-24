package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
)

type ggufHeader struct {
	Version       uint32
	TensorCount   uint64
	MetadataCount uint64
}

func readGGUFHeader(
	path string,
) (ggufHeader, error) {
	var header ggufHeader

	info, err := os.Lstat(path)

	if err != nil {
		return header, err
	}

	if !info.Mode().IsRegular() ||
		info.Size() < 24 {
		return header, fmt.Errorf(
			"invalid GGUF file",
		)
	}

	file, err := os.Open(path)

	if err != nil {
		return header, err
	}

	defer file.Close()

	var raw [24]byte

	if _, err := io.ReadFull(
		file, raw[:],
	); err != nil {
		return header, err
	}

	if string(raw[:4]) != "GGUF" {
		return header, fmt.Errorf(
			"invalid GGUF magic",
		)
	}

	header.Version = binary.LittleEndian.
		Uint32(raw[4:8])

	header.TensorCount = binary.LittleEndian.
		Uint64(raw[8:16])

	header.MetadataCount = binary.LittleEndian.
		Uint64(raw[16:24])

	if header.Version != 3 {
		return header, fmt.Errorf(
			"unsupported GGUF version: %d",
			header.Version,
		)
	}

	if header.TensorCount == 0 ||
		header.TensorCount > 10_000_000 {
		return header, fmt.Errorf(
			"invalid GGUF tensor count",
		)
	}

	if header.MetadataCount == 0 ||
		header.MetadataCount > 1_000_000 {
		return header, fmt.Errorf(
			"invalid GGUF metadata count",
		)
	}

	return header, nil
}
