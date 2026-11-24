package main

import (
	"ai-cluster/protocol"
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type runtimeContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r runtimeContextReader) Read(
	p []byte,
) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}

	return r.reader.Read(p)
}

func extractRuntimePackage(
	ctx context.Context,
	archivePath string,
	destination string,
	p protocol.RuntimePackage,
) error {
	if err := verifyArtifactFile(
		ctx,
		archivePath,
		p.Size,
		p.SHA256,
	); err != nil {
		return err
	}

	archive, err := zip.OpenReader(archivePath)

	if err != nil {
		return err
	}

	defer archive.Close()

	if len(archive.File) != len(p.Files) {
		return fmt.Errorf("ZIP inventory count mismatch")
	}

	expected := make(map[string]protocol.RuntimeFile)

	for _, file := range p.Files {
		if !safeRuntimeFilename(file.Path) ||
			!validArtifactHash(file.SHA256) ||
			file.Size < 0 ||
			file.Size > 1024*1024*1024 {
			return fmt.Errorf("invalid extraction inventory")
		}

		key := strings.ToLower(file.Path)

		if _, exists := expected[key]; exists {
			return fmt.Errorf("duplicate inventory entry")
		}

		expected[key] = file
	}

	seen := make(map[string]bool)

	var extracted int64

	for _, entry := range archive.File {
		if err := ctx.Err(); err != nil {
			return err
		}

		if !safeRuntimeFilename(entry.Name) ||
			!entry.Mode().IsRegular() {
			return fmt.Errorf(
				"unsafe ZIP entry: %q",
				entry.Name,
			)
		}

		key := strings.ToLower(entry.Name)

		file, exists := expected[key]

		if !exists ||
			seen[key] ||
			entry.Name != file.Path {
			return fmt.Errorf(
				"unexpected ZIP entry: %q",
				entry.Name,
			)
		}

		seen[key] = true

		if entry.UncompressedSize64 != uint64(file.Size) {
			return fmt.Errorf(
				"ZIP file size mismatch: %s",
				entry.Name,
			)
		}

		extracted += file.Size

		if extracted > p.ExtractedBytes {
			return fmt.Errorf("extraction limit exceeded")
		}

		if err := extractRuntimeFile(
			ctx,
			entry,
			filepath.Join(destination, file.Path),
			file,
		); err != nil {
			return err
		}
	}

	if len(seen) != len(expected) ||
		extracted != p.ExtractedBytes {
		return fmt.Errorf("incomplete package extraction")
	}

	return nil
}

func extractRuntimeFile(
	ctx context.Context,
	entry *zip.File,
	destination string,
	expected protocol.RuntimeFile,
) error {
	source, err := entry.Open()

	if err != nil {
		return err
	}

	defer source.Close()

	target, err := os.OpenFile(
		destination,
		os.O_CREATE|os.O_EXCL|os.O_WRONLY,
		0600,
	)

	if err != nil {
		return err
	}

	completed := false

	defer func() {
		target.Close()

		if !completed {
			os.Remove(destination)
		}
	}()

	digest := sha256.New()

	reader := runtimeContextReader{
		ctx:    ctx,
		reader: source,
	}

	written, err := io.Copy(
		io.MultiWriter(target, digest),
		io.LimitReader(reader, expected.Size+1),
	)

	if err != nil {
		return err
	}

	if written != expected.Size {
		return fmt.Errorf(
			"extracted file size mismatch: %s",
			expected.Path,
		)
	}

	if hex.EncodeToString(digest.Sum(nil)) !=
		expected.SHA256 {
		return fmt.Errorf(
			"extracted file SHA256 mismatch: %s",
			expected.Path,
		)
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if err := target.Sync(); err != nil {
		return err
	}

	if err := target.Close(); err != nil {
		return err
	}

	completed = true

	return nil
}
