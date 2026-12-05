// Package deploybundle stages the locked upstream assets in a Tack release.
package deploybundle

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
)

const maxAssetBytes = 32 << 20

var (
	errEmptyLock = errors.New("dependency lock must list at least one asset")
	errAssetPath = errors.New("asset path must be relative to the bundle")
	errAssetHTTP = errors.New("asset download failed")
	errAssetSize = errors.New("asset exceeds size limit")
	errAssetHash = errors.New("asset SHA-256 mismatch")
)

type asset struct {
	Path   string `json:"path"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
}

// Run stages the release dependencies and returns the command exit code.
// It reads deploy/upstream.json and verifies each asset before writing it
// into the release directory.
//
// For example:
//
//	fetch-deploy-dependencies /tmp/tack-release
func Run() int {
	command := &cobra.Command{
		Use:           "fetch-deploy-dependencies BUNDLE_DIRECTORY",
		Short:         "Stage the locked Kubernetes release dependencies",
		Args:          cobra.ExactArgs(1),
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return stageDependencies(cmd.Context(), args[0])
		},
	}

	if err := command.Execute(); err != nil {
		slog.Error("deploy_bundle.stage_failed", slog.String("error", err.Error()))

		return 1
	}

	return 0
}

func readAssets() ([]asset, error) {
	lock, err := os.ReadFile("deploy/upstream.json")
	if err != nil {
		slog.Error("deploy_bundle.lock_read_failed", slog.String("error", err.Error()))

		return nil, fmt.Errorf("read dependency lock: %w", err)
	}

	var assets []asset
	if err := json.Unmarshal(lock, &assets); err != nil {
		slog.Error("deploy_bundle.lock_parse_failed", slog.String("error", err.Error()))

		return nil, fmt.Errorf("parse dependency lock: %w", err)
	}

	if len(assets) == 0 {
		return nil, errEmptyLock
	}

	return assets, nil
}

func stageDependencies(ctx context.Context, directory string) error {
	assets, err := readAssets()
	if err != nil {
		slog.ErrorContext(ctx, "deploy_bundle.lock_failed", slog.String("error", err.Error()))

		return err
	}

	root, err := os.OpenRoot(directory)
	if err != nil {
		slog.ErrorContext(ctx, "deploy_bundle.open_failed", slog.String("error", err.Error()))

		return fmt.Errorf("open release directory: %w", err)
	}
	defer root.Close()

	client := &http.Client{Timeout: time.Minute}

	for _, dependency := range assets {
		if err := writeAsset(ctx, client, root, dependency); err != nil {
			slog.ErrorContext(
				ctx,
				"deploy_bundle.asset_failed",
				slog.String("path", dependency.Path),
				slog.String("error", err.Error()),
			)

			return fmt.Errorf("stage %s: %w", dependency.Path, err)
		}
	}

	return nil
}

func readAsset(ctx context.Context, client *http.Client, dependency asset) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, dependency.URL, nil)
	if err != nil {
		slog.ErrorContext(ctx, "deploy_bundle.request_failed", slog.String("error", err.Error()))

		return nil, fmt.Errorf("prepare asset download: %w", err)
	}

	response, err := client.Do(request)
	if err != nil {
		slog.ErrorContext(ctx, "deploy_bundle.download_failed", slog.String("error", err.Error()))

		return nil, fmt.Errorf("download %s: %w", dependency.URL, err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(
			"%w: %s returned HTTP %d",
			errAssetHTTP,
			dependency.URL,
			response.StatusCode,
		)
	}

	contents, err := io.ReadAll(io.LimitReader(response.Body, maxAssetBytes+1))
	if err != nil {
		slog.ErrorContext(ctx, "deploy_bundle.response_failed", slog.String("error", err.Error()))

		return nil, fmt.Errorf("read asset: %w", err)
	}

	if len(contents) > maxAssetBytes {
		return nil, fmt.Errorf("%w: %d bytes", errAssetSize, maxAssetBytes)
	}

	if digest := fmt.Sprintf("%x", sha256.Sum256(contents)); digest != dependency.SHA256 {
		return nil, fmt.Errorf("%w: got %s, expected %s", errAssetHash, digest, dependency.SHA256)
	}

	return contents, nil
}

func writeAsset(ctx context.Context, client *http.Client, root *os.Root, dependency asset) error {
	if !filepath.IsLocal(dependency.Path) {
		return errAssetPath
	}

	contents, err := readAsset(ctx, client, dependency)
	if err != nil {
		return err
	}

	if err := root.MkdirAll(filepath.Dir(dependency.Path), 0o755); err != nil {
		slog.ErrorContext(ctx, "deploy_bundle.directory_failed", slog.String("error", err.Error()))

		return fmt.Errorf("create asset directory: %w", err)
	}

	if err := root.WriteFile(dependency.Path, contents, 0o600); err != nil {
		slog.ErrorContext(ctx, "deploy_bundle.write_failed", slog.String("error", err.Error()))

		return fmt.Errorf("write asset: %w", err)
	}

	return nil
}
