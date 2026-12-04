package main

import (
	"ai-cluster/protocol"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const maxArtifactBytes int64 = 2 * 1024 * 1024 * 1024

const maxModelArtifactBytes int64 = 256 * 1024 * 1024 * 1024

type artifactSpec struct {
	Filename  string
	SHA256    string
	Size      int64
	Extension string
	MaxBytes  int64
}

const runtimeArtifactBase = "https://clusternode.prestapp.xyz/downloads/artifacts/sha256"

var artifactDownloadGate = make(chan struct{}, 1)

var artifactClient = &http.Client{
	Transport: newUpdateTransport(),

	Timeout: 6 * time.Hour,

	CheckRedirect: func(
		*http.Request,
		[]*http.Request,
	) error {
		return http.ErrUseLastResponse
	},
}

func downloadRuntimePackage(
	ctx context.Context,
	p protocol.RuntimePackage,
	dataDir string,
) (string, error) {
	if !validArtifactHash(p.SHA256) {
		return "", fmt.Errorf("invalid artifact hash")
	}

	return downloadArtifactFrom(
		ctx,
		p,
		filepath.Join(dataDir, "downloads", "sha256"),
		runtimeArtifactBase+"/"+p.SHA256+".zip",
		artifactClient,
	)
}

func verifyArtifactFile(
	ctx context.Context,
	path string,
	expectedSize int64,
	expectedHash string,
) error {
	info, err := os.Lstat(path)

	if err != nil {
		return err
	}

	if !info.Mode().IsRegular() ||
		info.Size() != expectedSize {
		return fmt.Errorf("invalid artifact file size or type")
	}

	file, err := os.Open(path)

	if err != nil {
		return err
	}

	defer file.Close()

	hash := sha256.New()
	buffer := make([]byte, 1024*1024)

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		n, err := file.Read(buffer)

		if n > 0 {
			hash.Write(buffer[:n])
		}

		if err == io.EOF {
			break
		}

		if err != nil {
			return err
		}
	}

	digest := hex.EncodeToString(hash.Sum(nil))

	if digest != expectedHash {
		return fmt.Errorf("artifact SHA256 mismatch")
	}

	return nil
}

func downloadArtifactFrom(
	ctx context.Context,
	p protocol.RuntimePackage,
	dir string,
	url string,
	client *http.Client,
) (string, error) {
	return downloadSharedArtifactFrom(
		ctx,
		artifactSpec{
			Filename:  p.Filename,
			SHA256:    p.SHA256,
			Size:      p.Size,
			Extension: ".zip",
			MaxBytes:  maxArtifactBytes,
		},
		dir,
		url,
		client,
	)
}

func downloadGenericArtifactFrom(
	ctx context.Context,
	p artifactSpec,
	dir string,
	url string,
	client *http.Client,
) (resultPath string, resultErr error) {
	if !validArtifactHash(p.SHA256) ||
		p.Size <= 0 ||
		p.Size > p.MaxBytes ||
		p.MaxBytes <= 0 ||
		p.MaxBytes > maxModelArtifactBytes ||
		(p.Extension != ".zip" && p.Extension != ".gguf") {
		return "", fmt.Errorf("invalid artifact metadata")
	}

	select {
	case artifactDownloadGate <- struct{}{}:
		defer func() {
			<-artifactDownloadGate
		}()

	case <-ctx.Done():
		return "", ctx.Err()
	}

	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}

	target := filepath.Join(dir, p.SHA256+p.Extension)
	partial := filepath.Join(dir, p.SHA256+".part")

	operationKind := "runtime"

	if p.Extension == ".gguf" {
		operationKind = "model"
	}

	operationID := localOperations.begin(
		operationKind,
		p.Filename,
		p.Size,
		partial,
	)

	defer func() {
		localOperations.finish(operationID, resultErr)
	}()

	if _, err := os.Lstat(target); err == nil {
		if err := verifyArtifactFile(
			ctx, target, p.Size, p.SHA256,
		); err == nil {
			return target, nil
		}

		if ctx.Err() != nil {
			return "", ctx.Err()
		}

		if err := os.Remove(target); err != nil {
			return "", err
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}

	if reuseLegacyArtifact(ctx, dir, target, p) {
		return target, nil
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	if info, err := os.Lstat(partial); err == nil {
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("unsafe partial artifact")
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}

	file, err := os.OpenFile(
		partial,
		os.O_CREATE|os.O_RDWR,
		0600,
	)

	if err != nil {
		return "", err
	}

	var closeOnce sync.Once
	var closeErr error

	closeFile := func() error {
		closeOnce.Do(func() {
			closeErr = file.Close()
		})

		return closeErr
	}

	defer closeFile()

	info, err := file.Stat()

	if err != nil {
		return "", err
	}

	offset := info.Size()

	if offset > p.Size {
		if err := file.Truncate(0); err != nil {
			return "", err
		}

		offset = 0
	}

	if offset < p.Size {
		free, _, err := diskSpace(dir)

		if err != nil {
			return "", err
		}

		if free < uint64(p.Size-offset) {
			return "", fmt.Errorf("insufficient disk for artifact")
		}

		transfer := &UpdateManifest{
			Size:     p.Size,
			SHA256:   p.SHA256,
			Filename: p.Filename,
		}

		if err := appendUpdateData(
			ctx,
			file,
			transfer,
			url,
			client,
			offset,
		); err != nil {
			return "", err
		}
	}

	if err := file.Sync(); err != nil {
		return "", err
	}

	if err := closeFile(); err != nil {
		return "", err
	}

	if err := verifyArtifactFile(
		ctx,
		partial,
		p.Size,
		p.SHA256,
	); err != nil {
		if ctx.Err() == nil {
			os.Remove(partial)
		}

		return "", err
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	if err := os.Rename(partial, target); err != nil {
		return "", err
	}

	return target, nil
}
