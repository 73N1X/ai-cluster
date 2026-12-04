package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var partialUpdatePattern = regexp.MustCompile(
	`^update-[0-9]+-[a-f0-9]{64}\.part$`,
)

func partialUpdatePath(
	dir string,
	m *UpdateManifest,
) string {
	return filepath.Join(
		dir,
		fmt.Sprintf(
			"update-%d-%s.part",
			m.Sequence,
			strings.ToLower(m.SHA256),
		),
	)
}

func validateContentRange(
	value string,
	offset, total int64,
) error {
	expected := fmt.Sprintf(
		"bytes %d-%d/%d",
		offset, total-1, total,
	)

	if value != expected {
		return fmt.Errorf(
			"invalid Content-Range: got %q, expected %q",
			value, expected,
		)
	}

	return nil
}

func cleanupObsoletePartials(
	dir, current string,
) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	for _, entry := range entries {
		if !entry.Type().IsRegular() ||
			!partialUpdatePattern.MatchString(entry.Name()) {
			continue
		}

		path := filepath.Join(dir, entry.Name())

		if path == current {
			continue
		}

		if err := os.Remove(path); err == nil {
			log.Printf(
				"Obsolete partial removed: %s",
				entry.Name(),
			)
		}
	}
}

func downloadUpdate(
	ctx context.Context,
	manifest *UpdateManifest,
	dir string,
) (string, error) {
	return downloadUpdateFrom(
		ctx,
		manifest,
		dir,
		updateURL()+"/"+manifest.Filename,
		updateClient,
	)
}

func downloadUpdateFrom(
	ctx context.Context,
	m *UpdateManifest,
	dir, url string,
	client *http.Client,
) (resultPath string, resultErr error) {

	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}

	path := partialUpdatePath(dir, m)

	operationID := localOperations.begin(
		"update",
		m.Filename,
		m.Size,
		path,
	)

	defer func() {
		localOperations.finish(operationID, resultErr)
	}()

	cleanupObsoletePartials(dir, path)

	file, err := os.OpenFile(
		path,
		os.O_CREATE|os.O_RDWR,
		0600,
	)

	if err != nil {
		return "", err
	}

	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return "", err
	}

	offset := info.Size()

	if offset > m.Size {
		if err := file.Truncate(0); err != nil {
			return "", err
		}

		offset = 0
	}

	if offset < m.Size {
		if err := appendUpdateData(
			ctx, file, m, url, client, offset,
		); err != nil {
			return "", err
		}
	}

	if err := file.Sync(); err != nil {
		return "", err
	}

	info, err = file.Stat()
	if err != nil {
		return "", err
	}

	if info.Size() != m.Size {
		return "", fmt.Errorf(
			"incomplete update: %d/%d bytes",
			info.Size(), m.Size,
		)
	}

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}

	hash := sha256.New()

	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}

	digest := hex.EncodeToString(hash.Sum(nil))

	if !strings.EqualFold(digest, m.SHA256) {
		file.Close()
		os.Remove(path)

		return "", fmt.Errorf(
			"update SHA256 mismatch; partial discarded",
		)
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	if err := file.Close(); err != nil {
		return "", err
	}

	target := path + ".exe"

	if err := os.Remove(target); err != nil &&
		!os.IsNotExist(err) {
		return "", err
	}

	if err := os.Rename(path, target); err != nil {
		return "", err
	}

	return target, nil
}

func appendUpdateData(
	ctx context.Context,
	file *os.File,
	m *UpdateManifest,
	url string,
	client *http.Client,
	offset int64,
) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	req, err := http.NewRequestWithContext(
		ctx, http.MethodGet, url, nil,
	)

	if err != nil {
		return err
	}

	req.Header.Set("Accept-Encoding", "identity")

	if offset > 0 {
		req.Header.Set(
			"Range",
			"bytes="+strconv.FormatInt(offset, 10)+"-",
		)

		log.Printf(
			"Resuming update from %.2f/%.2f MiB",
			float64(offset)/1048576,
			float64(m.Size)/1048576,
		)
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}

	defer resp.Body.Close()

	encoding := resp.Header.Get("Content-Encoding")

	if encoding != "" &&
		!strings.EqualFold(encoding, "identity") {
		return fmt.Errorf(
			"unexpected Content-Encoding: %s",
			encoding,
		)
	}

	switch resp.StatusCode {
	case http.StatusPartialContent:
		if err := validateContentRange(
			resp.Header.Get("Content-Range"),
			offset,
			m.Size,
		); err != nil {
			return err
		}

	case http.StatusOK:
		if offset > 0 {
			log.Print(
				"Server ignored Range; restarting download",
			)

			if err := file.Truncate(0); err != nil {
				return err
			}

			offset = 0
		}

	default:
		return fmt.Errorf(
			"download HTTP %d",
			resp.StatusCode,
		)
	}

	remaining := m.Size - offset

	if resp.ContentLength >= 0 &&
		resp.ContentLength != remaining {
		return fmt.Errorf(
			"unexpected Content-Length: %d",
			resp.ContentLength,
		)
	}

	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return err
	}

	progress := monitorUpdateDownload(
		ctx, cancel, resp.Body, m.Size, offset,
	)

	written, copyErr := io.Copy(
		file,
		io.LimitReader(progress, remaining+1),
	)

	cancel()

	if written > remaining {
		if err := file.Truncate(offset); err != nil {
			return err
		}

		return fmt.Errorf("oversized update response")
	}

	if err := file.Sync(); err != nil {
		return err
	}

	if copyErr != nil {
		log.Printf(
			"Partial update retained: %.2f/%.2f MiB",
			float64(offset+written)/1048576,
			float64(m.Size)/1048576,
		)

		return copyErr
	}

	if written != remaining {
		return io.ErrUnexpectedEOF
	}

	return nil
}
