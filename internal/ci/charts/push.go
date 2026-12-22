package charts

import (
	"context"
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
	actorEnvVar     = "GITHUB_ACTOR"
	ghcrAuthEnvVar  = "GHCR_TOKEN"
	ociSchemePrefix = "oci://"
)

var (
	errMissingArtifactDir = errors.New("artifact directory is required")
	errInvalidRegistryURL = errors.New("registry URL must start with oci:// and include a host")
	errPushDigest         = errors.New("OCI registry push did not return a valid SHA-256 digest")
)

// Push verifies every packaged chart archive in artifactDir against its
// .sha256 file, pushes each archive to registryURL, writes the digest-pinned
// references to stdout, and appends them to GITHUB_OUTPUT when set.
//
// Example output:
//
//	tack=oci://ghcr.io/agoodkind/tack@sha256:0123456789abcdef...
func Push(ctx context.Context, artifactDir, registryURL string, stdout io.Writer) error {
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
			ctx,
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

func pushChartArchive(
	ctx context.Context,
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
	created := registry.PushOptCreationTime(stat.ModTime().UTC().Format(time.RFC3339))
	push := func() (*registry.PushResult, error) {
		return client.Push(archiveBytes, targetRef, created)
	}
	result, err := retryChartPush(ctx, targetRef, push)
	if err != nil {
		return "", err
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
