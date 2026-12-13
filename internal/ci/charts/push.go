package charts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"helm.sh/helm/v4/pkg/registry"

	"goodkind.io/tack/internal/ci/image/reference"
)

const (
	actorEnvVar         = "GITHUB_ACTOR"
	ghcrAuthEnvVar      = "GHCR_TOKEN"
	ociSchemePrefix     = "oci://"
	expectedChecksumLen = 1
)

var (
	errMissingArtifactDir = errors.New("artifact directory is required")
	errInvalidRegistryURL = errors.New("registry URL must start with oci:// and include a host")
	errArchiveChecksum    = errors.New("packaged chart archive SHA-256 mismatch")
	errChecksumCount      = errors.New("chart checksum file must contain exactly one entry")
	errPushDigest         = errors.New("OCI registry push did not return a valid SHA-256 digest")
)

// Push verifies every packaged chart archive in artifactDir against its
// .sha256 file, pushes each archive to registryURL, writes the digest-pinned
// references to stdout, and appends them to GITHUB_OUTPUT when set.
//
// Example:
//
//	if err := charts.Push(ctx, dir, "oci://ghcr.io/agoodkind", os.Stdout); err != nil {
//		return err
//	}
func Push(_ context.Context, artifactDir, registryURL string, stdout io.Writer) error {
	if artifactDir == "" {
		return errMissingArtifactDir
	}

	registryHost, registryPath, err := parseOCIRegistry(registryURL)
	if err != nil {
		return err
	}

	actor, err := readRequiredEnv(actorEnvVar)
	if err != nil {
		return err
	}

	token, err := readRequiredEnv(ghcrAuthEnvVar)
	if err != nil {
		return err
	}

	client, err := registry.NewClient(
		registry.ClientOptBasicAuthForHost(registryHost, actor, token),
		registry.ClientOptEnableCache(true),
	)
	if err != nil {
		slog.Error("charts.registry_client_failed", slog.Any("error", err))

		return fmt.Errorf("create OCI registry client: %w", err)
	}

	root, err := os.OpenRoot(artifactDir)
	if err != nil {
		slog.Error(
			"charts.artifact_dir_failed",
			slog.String("dir", artifactDir),
			slog.Any("error", err),
		)

		return fmt.Errorf("open artifact directory %s: %w", artifactDir, err)
	}
	defer closeRoot(root, artifactDir)

	var references strings.Builder

	for _, chartName := range publishedCharts {
		chartRef, err := pushChartArchive(
			root,
			artifactDir,
			client,
			registryURL,
			registryPath,
			chartName,
		)
		if err != nil {
			return err
		}

		references.WriteString(chartName)
		references.WriteByte('=')
		references.WriteString(chartRef)
		references.WriteByte('\n')
	}

	slog.Info("charts.push_completed", slog.Int("count", len(publishedCharts)))

	return writePushOutputs(stdout, references.String())
}

func parseOCIRegistry(registryURL string) (string, string, error) {
	if !strings.HasPrefix(registryURL, ociSchemePrefix) {
		err := fmt.Errorf("%w: %q", errInvalidRegistryURL, registryURL)
		slog.Error(
			"charts.registry_rejected",
			slog.String("registry", registryURL),
			slog.Any("error", err),
		)

		return "", "", err
	}

	trimmed := strings.TrimSuffix(strings.TrimPrefix(registryURL, ociSchemePrefix), "/")
	host, rest, hasSlash := strings.Cut(trimmed, "/")
	if host == "" || !hasSlash || rest == "" {
		err := fmt.Errorf("%w: %q", errInvalidRegistryURL, registryURL)
		slog.Error(
			"charts.registry_rejected",
			slog.String("registry", registryURL),
			slog.Any("error", err),
		)

		return "", "", err
	}

	return host, trimmed, nil
}

func readVerifiedArchive(root *os.Root, chartName string) (string, []byte, error) {
	checksumBytes, err := root.ReadFile(chartName + shaFileExtension)
	if err != nil {
		slog.Error(
			"charts.checksum_read_failed",
			slog.String("chart", chartName),
			slog.Any("error", err),
		)

		return "", nil, fmt.Errorf("read checksum for %s: %w", chartName, err)
	}

	entries, err := ParseChecksums(string(checksumBytes))
	if err != nil {
		return "", nil, err
	}

	if len(entries) != expectedChecksumLen {
		countErr := fmt.Errorf("%w: %s had %d entries", errChecksumCount, chartName, len(entries))
		slog.Error(
			"charts.checksum_count_invalid",
			slog.String("chart", chartName),
			slog.Any("error", countErr),
		)

		return "", nil, countErr
	}

	entry := entries[0]
	archiveBytes, err := root.ReadFile(entry.FileName)
	if err != nil {
		slog.Error(
			"charts.archive_read_failed",
			slog.String("archive", entry.FileName),
			slog.Any("error", err),
		)

		return "", nil, fmt.Errorf("read archive %s: %w", entry.FileName, err)
	}

	sum := sha256.Sum256(archiveBytes)
	if actual := hex.EncodeToString(sum[:]); actual != entry.Digest {
		digestErr := fmt.Errorf(
			"%w: %s got %s, expected %s",
			errArchiveChecksum,
			entry.FileName,
			actual,
			entry.Digest,
		)
		slog.Error(
			"charts.archive_checksum_mismatch",
			slog.String("archive", entry.FileName),
			slog.Any("error", digestErr),
		)

		return "", nil, digestErr
	}

	return entry.FileName, archiveBytes, nil
}

func pushChartArchive(
	root *os.Root,
	artifactDir string,
	client *registry.Client,
	registryURL string,
	registryPath string,
	chartName string,
) (string, error) {
	archiveName, archiveBytes, err := readVerifiedArchive(root, chartName)
	if err != nil {
		return "", err
	}

	chartVersion, err := readChartVersion(filepath.Join(artifactDir, archiveName))
	if err != nil {
		return "", err
	}

	stat, err := root.Stat(archiveName)
	if err != nil {
		slog.Error(
			"charts.archive_stat_failed",
			slog.String("archive", archiveName),
			slog.Any("error", err),
		)

		return "", fmt.Errorf("stat archive %s: %w", archiveName, err)
	}

	targetRef := fmt.Sprintf("%s:%s", path.Join(registryPath, chartName), chartVersion)
	result, err := client.Push(
		archiveBytes,
		targetRef,
		registry.PushOptCreationTime(stat.ModTime().UTC().Format(time.RFC3339)),
	)
	if err != nil {
		slog.Error(
			"charts.push_failed",
			slog.String("reference", targetRef),
			slog.Any("error", err),
		)

		return "", fmt.Errorf("push %s to %s: %w", archiveName, targetRef, err)
	}

	if result.Manifest == nil || !reference.IsDigest(result.Manifest.Digest) {
		digestErr := fmt.Errorf("%w: %s", errPushDigest, targetRef)
		slog.Error(
			"charts.push_digest_invalid",
			slog.String("reference", targetRef),
			slog.Any("error", digestErr),
		)

		return "", digestErr
	}

	return fmt.Sprintf(
		"%s/%s@%s",
		strings.TrimSuffix(registryURL, "/"),
		chartName,
		result.Manifest.Digest,
	), nil
}
