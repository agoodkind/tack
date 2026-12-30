// Package overlay verifies that vendored container overlay files match their
// pinned upstream image files plus committed unified diff patches.
package overlay

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

const (
	fdbVersionPrefix   = "ARG FDB_VERSION="
	upstreamScriptPath = "var/fdb/scripts/fdb.bash"
	overlayPath        = "fdb-overlay/fdb.bash"
	shaPath            = "fdb-overlay/fdb.bash.upstream.sha256"
	patchPath          = "fdb-overlay/fdb.bash.patch"
)

var (
	errMissingFDBVersion = errors.New("could not read FDB_VERSION from Dockerfile")
	errUpstreamNotFound  = errors.New("upstream file not found in container image")
	errUpstreamDrift     = errors.New("upstream file sha256 does not match recorded digest")
	errOverlayDrift      = errors.New("vendored overlay does not match upstream plus patch")
)

// Verify checks every vendored container overlay against its pinned upstream
// image and committed patch file.
//
// It locates the repository root from the current directory or its parent,
// reads FDB_VERSION from Dockerfile, fetches the pinned image via
// go-containerregistry, extracts the upstream script, and validates both the
// recorded SHA-256 digest and the reconstructed patched overlay.
//
// Example output text:
//
//	Overlay drift check passed: every overlay matches its pinned upstream (sha256) + patch.
func Verify(stdout io.Writer) error {
	repoRoot, err := findRepoRoot()
	if err != nil {
		slog.Error("overlay.repo_root_not_found", slog.Any("error", err))

		return fmt.Errorf("locate repository root: %w", err)
	}

	version, err := readFDBVersion(filepath.Join(repoRoot, "Dockerfile"))
	if err != nil {
		slog.Error("overlay.fdb_version_failed", slog.Any("error", err))

		return err
	}

	imageRef := "index.docker.io/foundationdb/foundationdb:" + version
	upstreamBytes, err := extractFromImage(context.Background(), imageRef, upstreamScriptPath, nil)
	if err != nil {
		slog.Error("overlay.extract_failed", slog.String("image", imageRef), slog.Any("error", err))

		return err
	}

	if err := VerifyBytes(
		upstreamBytes,
		filepath.Join(repoRoot, overlayPath),
		filepath.Join(repoRoot, shaPath),
		filepath.Join(repoRoot, patchPath),
	); err != nil {
		slog.Error("overlay.drift_detected", slog.String("image", imageRef), slog.Any("error", err))

		return err
	}

	if _, err := fmt.Fprintln(
		stdout,
		"Overlay drift check passed: every overlay matches its pinned upstream (sha256) + patch.",
	); err != nil {
		slog.Error("overlay.output_failed", slog.Any("error", err))

		return fmt.Errorf("write overlay result: %w", err)
	}

	return nil
}

// VerifyBytes validates upstreamBytes against the recorded SHA-256 file,
// applies patchFile, and compares the result against overlayFile.
//
// It returns errUpstreamDrift when the SHA-256 differs and errOverlayDrift
// when the patched output does not match overlayFile byte-for-byte.
//
// Example expected hash layout:
//
//	e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855
func VerifyBytes(upstreamBytes []byte, overlayFile, shaFile, patchFile string) error {
	wantSHA, err := os.ReadFile(filepath.Clean(shaFile))
	if err != nil {
		slog.Error("overlay.sha_read_failed", slog.String("path", shaFile), slog.Any("error", err))

		return fmt.Errorf("read upstream sha256 %s: %w", shaFile, err)
	}

	sum := sha256.Sum256(upstreamBytes)
	got := hex.EncodeToString(sum[:])
	want := strings.TrimSpace(string(wantSHA))
	if got != want {
		return fmt.Errorf("%w: got %s, want %s", errUpstreamDrift, got, want)
	}

	patchBytes, err := os.ReadFile(filepath.Clean(patchFile))
	if err != nil {
		slog.Error(
			"overlay.patch_read_failed",
			slog.String("path", patchFile),
			slog.Any("error", err),
		)

		return fmt.Errorf("read overlay patch %s: %w", patchFile, err)
	}

	reconstructed, err := applyUnifiedPatch(string(upstreamBytes), string(patchBytes))
	if err != nil {
		slog.Error(
			"overlay.patch_apply_failed",
			slog.String("path", patchFile),
			slog.Any("error", err),
		)

		return fmt.Errorf("apply patch %s: %w", patchFile, err)
	}

	wantOverlay, err := os.ReadFile(filepath.Clean(overlayFile))
	if err != nil {
		slog.Error(
			"overlay.file_read_failed",
			slog.String("path", overlayFile),
			slog.Any("error", err),
		)

		return fmt.Errorf("read overlay %s: %w", overlayFile, err)
	}

	if !bytes.Equal(reconstructed, wantOverlay) {
		return fmt.Errorf("%w: %s", errOverlayDrift, overlayFile)
	}

	return nil
}

func findRepoRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		slog.Error("overlay.cwd_failed", slog.Any("error", err))

		return "", fmt.Errorf("read working directory: %w", err)
	}

	for _, candidate := range []string{cwd, filepath.Dir(cwd)} {
		if _, statErr := os.Stat(filepath.Join(candidate, "Dockerfile")); statErr == nil {
			return candidate, nil
		}
	}

	missingErr := fmt.Errorf("%w in %s", errMissingFDBVersion, cwd)
	slog.Error(
		"overlay.dockerfile_not_found",
		slog.String("cwd", cwd),
		slog.Any("error", missingErr),
	)

	return "", missingErr
}

func readFDBVersion(dockerfilePath string) (string, error) {
	raw, err := os.ReadFile(filepath.Clean(dockerfilePath))
	if err != nil {
		slog.Error(
			"overlay.dockerfile_read_failed",
			slog.String("path", dockerfilePath),
			slog.Any("error", err),
		)

		return "", fmt.Errorf("read Dockerfile: %w", err)
	}

	for line := range strings.SplitSeq(string(raw), "\n") {
		if after, ok := strings.CutPrefix(strings.TrimSpace(line), fdbVersionPrefix); ok {
			fields := strings.Fields(after)
			if len(fields) > 0 {
				return fields[0], nil
			}
		}
	}

	return "", errMissingFDBVersion
}

func extractFromImage(
	ctx context.Context,
	imageRef string,
	targetPath string,
	options []remote.Option,
) ([]byte, error) {
	ref, err := name.ParseReference(imageRef, name.StrictValidation)
	if err != nil {
		slog.Error(
			"overlay.ref_parse_failed",
			slog.String("image", imageRef),
			slog.Any("error", err),
		)

		return nil, fmt.Errorf("parse image reference %s: %w", imageRef, err)
	}

	opts := append(
		[]remote.Option{
			remote.WithContext(ctx),
			remote.WithAuthFromKeychain(authn.DefaultKeychain),
		},
		options...,
	)
	img, err := remote.Image(ref, opts...)
	if err != nil {
		slog.Error(
			"overlay.image_pull_failed",
			slog.String("image", imageRef),
			slog.Any("error", err),
		)

		return nil, fmt.Errorf("pull image %s: %w", imageRef, err)
	}

	reader := mutate.Extract(img)
	defer func() { _ = reader.Close() }()

	tarReader := tar.NewReader(reader)
	cleanTarget := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(targetPath)), "/")

	for {
		header, nextErr := tarReader.Next()
		if errors.Is(nextErr, io.EOF) {
			notFoundErr := fmt.Errorf("%w: %s in %s", errUpstreamNotFound, targetPath, imageRef)
			slog.Error(
				"overlay.upstream_missing",
				slog.String("path", targetPath),
				slog.Any("error", notFoundErr),
			)

			return nil, notFoundErr
		}

		if nextErr != nil {
			slog.Error(
				"overlay.tar_read_failed",
				slog.String("image", imageRef),
				slog.Any("error", nextErr),
			)

			return nil, fmt.Errorf("read tar from %s: %w", imageRef, nextErr)
		}

		entryPath := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(header.Name)), "/")
		if entryPath == cleanTarget {
			content, readErr := io.ReadAll(tarReader)
			if readErr != nil {
				slog.Error(
					"overlay.entry_read_failed",
					slog.String("path", targetPath),
					slog.Any("error", readErr),
				)

				return nil, fmt.Errorf("read %s from %s: %w", targetPath, imageRef, readErr)
			}

			return content, nil
		}
	}
}
