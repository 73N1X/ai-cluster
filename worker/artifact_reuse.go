package main

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// Only discover known artifact directories.
// Never import identity, credentials or channel state.
func legacyArtifactCandidates(
	dir string,
	p artifactSpec,
) []string {
	config, err := os.UserConfigDir()
	if err != nil {
		return nil
	}

	relative := filepath.Join(
		"downloads", "sha256",
	)

	if p.Extension == ".gguf" {
		relative = filepath.Join(
			"downloads", "models", "sha256",
		)
	}

	stable := filepath.Join(
		config, "InferionStable", relative,
	)

	dev := filepath.Join(
		config, "AICluster", relative,
	)

	shared := false

	if root, err := sharedArtifactRoot(); err == nil {
		shared = strings.EqualFold(
			filepath.Clean(dir),
			sharedArtifactDirectory(root, p.Extension),
		)
	}

	if !shared &&
		!strings.EqualFold(filepath.Clean(dir), stable) &&
		!strings.EqualFold(filepath.Clean(dir), dev) {
		return nil
	}

	filename := p.SHA256 + p.Extension
	candidates := make([]string, 0, 2)

	for _, root := range []string{stable, dev} {
		if strings.EqualFold(
			filepath.Clean(dir), root,
		) {
			continue
		}

		candidates = append(
			candidates,
			filepath.Join(root, filename),
		)
	}

	return candidates
}

func importVerifiedArtifact(
	ctx context.Context,
	source string,
	target string,
	p artifactSpec,
) error {
	if err := verifyArtifactFile(
		ctx, source, p.Size, p.SHA256,
	); err != nil {
		return err
	}

	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()

	temporary, err := os.CreateTemp(
		filepath.Dir(target),
		".artifact-import-",
	)
	if err != nil {
		return err
	}

	name := temporary.Name()

	defer os.Remove(name)
	defer temporary.Close()

	buffer := make([]byte, 1024*1024)

	var copied int64

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		n, readErr := input.Read(buffer)

		if n > 0 {
			copied += int64(n)

			if copied > p.Size {
				return io.ErrShortWrite
			}

			if _, err := temporary.Write(
				buffer[:n],
			); err != nil {
				return err
			}
		}

		if readErr == io.EOF {
			break
		}

		if readErr != nil {
			return readErr
		}
	}

	if err := temporary.Sync(); err != nil {
		return err
	}

	if err := temporary.Close(); err != nil {
		return err
	}

	if err := verifyArtifactFile(
		ctx, name, p.Size, p.SHA256,
	); err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	return os.Rename(name, target)
}

func reuseLegacyArtifact(
	ctx context.Context,
	dir string,
	target string,
	p artifactSpec,
) bool {
	for _, candidate := range legacyArtifactCandidates(
		dir, p,
	) {
		if ctx.Err() != nil {
			return false
		}

		if err := importVerifiedArtifact(
			ctx, candidate, target, p,
		); err != nil {
			continue
		}

		log.Printf(
			"Reused verified local artifact: %s | SHA256=%s",
			p.Filename,
			p.SHA256,
		)

		return true
	}

	return false
}
