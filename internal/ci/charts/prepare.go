package charts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"time"
)

const (
	checksumFileName   = "upstream.sha256"
	downloadTimeout    = time.Minute
	maxAssetBytes      = 32 << 20
	tidbChartURL       = "https://charts.pingcap.com/tidb-operator-v1.6.6.tgz"
	tidbCRDURL         = "https://raw.githubusercontent.com/pingcap/tidb-operator/v1.6.6/manifests/crd.yaml"
	fdbOperatorBaseURL = "https://raw.githubusercontent.com/FoundationDB/fdb-kubernetes-operator/v2.36.0/config"
	fdbDeploymentURL   = fdbOperatorBaseURL + "/samples/deployment.yaml"
	fdbClustersCRDURL  = fdbOperatorBaseURL + "/crd/bases/apps.foundationdb.org_foundationdbclusters.yaml"
	fdbBackupsCRDURL   = fdbOperatorBaseURL + "/crd/bases/apps.foundationdb.org_foundationdbbackups.yaml"
	fdbRestoresCRDURL  = fdbOperatorBaseURL + "/crd/bases/apps.foundationdb.org_foundationdbrestores.yaml"
)

var (
	upstreamURLs = map[string]map[string]string{
		"tack-tidb": {
			"charts/tidb-operator-v1.6.6.tgz": tidbChartURL,
			"crds/pingcap.yaml":               tidbCRDURL,
		},
		"foundationdb-operator": {
			"operator.yaml":      fdbDeploymentURL,
			"crds/clusters.yaml": fdbClustersCRDURL,
			"crds/backups.yaml":  fdbBackupsCRDURL,
			"crds/restores.yaml": fdbRestoresCRDURL,
		},
	}
	errMissingUpstreamURL = errors.New("upstream asset URL is not configured")
	errAssetHTTPStatus    = errors.New("upstream asset download returned non-200 status")
	errAssetSizeLimit     = errors.New("upstream asset exceeds size limit")
	errAssetDigest        = errors.New("upstream asset SHA-256 digest mismatch")
)

// Prepare downloads and verifies any pinned upstream assets declared in a
// chart's upstream.sha256 file. Charts without upstream.sha256 succeed without
// network access.
//
// Example:
//
//	if err := charts.Prepare(ctx, "foundationdb-operator"); err != nil {
//		return err
//	}
func Prepare(ctx context.Context, chartName string) error {
	chartDir, err := resolveChartDir(chartName)
	if err != nil {
		return err
	}

	root, err := os.OpenRoot(chartDir)
	if err != nil {
		slog.Error("charts.dir_open_failed", slog.String("dir", chartDir), slog.Any("error", err))

		return fmt.Errorf("open chart directory %s: %w", chartDir, err)
	}
	defer closeRoot(root, chartDir)

	checksumBytes, err := root.ReadFile(checksumFileName)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		slog.Error(
			"charts.checksum_read_failed",
			slog.String("chart", chartName),
			slog.Any("error", err),
		)

		return fmt.Errorf("read %s for %s: %w", checksumFileName, chartName, err)
	}

	entries, err := ParseChecksums(string(checksumBytes))
	if err != nil {
		return err
	}

	chartURLs := upstreamURLs[chartName]
	client := &http.Client{Timeout: downloadTimeout}
	stagedCount := 0

	for _, entry := range entries {
		if existingMatch(root, entry) {
			continue
		}

		assetURL, ok := chartURLs[entry.FileName]
		if !ok {
			missingErr := fmt.Errorf("%w: %s/%s", errMissingUpstreamURL, chartName, entry.FileName)
			slog.Error(
				"charts.asset_url_missing",
				slog.String("chart", chartName),
				slog.Any("error", missingErr),
			)

			return missingErr
		}

		contents, err := downloadAndVerify(ctx, client, assetURL, entry.Digest)
		if err != nil {
			return err
		}

		if err := writeRootFile(root, entry.FileName, contents); err != nil {
			return err
		}

		stagedCount++
	}

	slog.Info(
		"charts.assets_prepared",
		slog.String("chart", chartName),
		slog.Int("staged", stagedCount),
	)

	return nil
}

func existingMatch(root *os.Root, entry ChecksumEntry) bool {
	existing, err := root.ReadFile(entry.FileName)
	if err != nil {
		return false
	}

	sum := sha256.Sum256(existing)

	return hex.EncodeToString(sum[:]) == entry.Digest
}

func downloadAndVerify(
	ctx context.Context,
	client *http.Client,
	assetURL string,
	expectedDigest string,
) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
	if err != nil {
		slog.Error(
			"charts.request_build_failed",
			slog.String("url", assetURL),
			slog.Any("error", err),
		)

		return nil, fmt.Errorf("create request for %s: %w", assetURL, err)
	}

	response, err := client.Do(request)
	if err != nil {
		slog.Error("charts.download_failed", slog.String("url", assetURL), slog.Any("error", err))

		return nil, fmt.Errorf("download %s: %w", assetURL, err)
	}

	defer func() {
		if closeErr := response.Body.Close(); closeErr != nil {
			slog.Error("charts.response_close_failed", slog.Any("error", closeErr))
		}
	}()

	if response.StatusCode != http.StatusOK {
		statusErr := fmt.Errorf(
			"%w: %s returned %d",
			errAssetHTTPStatus,
			assetURL,
			response.StatusCode,
		)
		slog.Error(
			"charts.download_status",
			slog.String("url", assetURL),
			slog.Any("error", statusErr),
		)

		return nil, statusErr
	}

	contents, err := io.ReadAll(io.LimitReader(response.Body, maxAssetBytes+1))
	if err != nil {
		slog.Error(
			"charts.response_read_failed",
			slog.String("url", assetURL),
			slog.Any("error", err),
		)

		return nil, fmt.Errorf("read response from %s: %w", assetURL, err)
	}

	if len(contents) > maxAssetBytes {
		sizeErr := fmt.Errorf(
			"%w: %s exceeded %d bytes",
			errAssetSizeLimit,
			assetURL,
			maxAssetBytes,
		)
		slog.Error(
			"charts.asset_oversized",
			slog.String("url", assetURL),
			slog.Any("error", sizeErr),
		)

		return nil, sizeErr
	}

	sum := sha256.Sum256(contents)
	if actualDigest := hex.EncodeToString(sum[:]); actualDigest != expectedDigest {
		digestErr := fmt.Errorf(
			"%w: %s got %s, expected %s",
			errAssetDigest,
			assetURL,
			actualDigest,
			expectedDigest,
		)
		slog.Error(
			"charts.asset_digest_mismatch",
			slog.String("url", assetURL),
			slog.Any("error", digestErr),
		)

		return nil, digestErr
	}

	return contents, nil
}
