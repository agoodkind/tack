package charts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"helm.sh/helm/v4/pkg/action"

	"goodkind.io/tack/internal/ci/image/release"
)

const (
	shaFileExtension     = ".sha256"
	versionSHASeparator  = "-sha."
	outputDirPermissions = 0o755
)

var (
	errInvalidCommitSHA = errors.New("commit SHA must be 40 lowercase hexadecimal characters")
	errMissingOutputDir = errors.New("output directory is required")
)

// Package prepares upstream dependencies for chartName, builds a SHA-versioned
// archive in outputDir, and writes a matching .sha256 file.
//
// Example:
//
//	if err := charts.Package(ctx, "tack", commitSHA, outputDir); err != nil {
//		return err
//	}
func Package(ctx context.Context, chartName, commitSHA, outputDir string) error {
	chartDir, err := resolveChartDir(chartName)
	if err != nil {
		return err
	}

	if !release.IsCommitSHA(commitSHA) {
		shaErr := fmt.Errorf("%w: %q", errInvalidCommitSHA, commitSHA)
		slog.Error("charts.sha_rejected", slog.String("sha", commitSHA), slog.Any("error", shaErr))

		return shaErr
	}

	if outputDir == "" {
		return errMissingOutputDir
	}

	if err := Prepare(ctx, chartName); err != nil {
		return err
	}

	chartVersion, err := readChartVersion(chartDir)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(outputDir, outputDirPermissions); err != nil {
		slog.Error(
			"charts.output_dir_failed",
			slog.String("dir", outputDir),
			slog.Any("error", err),
		)

		return fmt.Errorf("create output directory %s: %w", outputDir, err)
	}

	releaseVersion := chartVersion + versionSHASeparator + commitSHA
	packager := action.NewPackage()
	packager.Version = releaseVersion
	packager.Destination = outputDir

	archivePath, err := packager.Run(chartDir, nil)
	if err != nil {
		slog.Error("charts.package_failed", slog.String("chart", chartName), slog.Any("error", err))

		return fmt.Errorf("package chart %s: %w", chartName, err)
	}

	if err := writeArchiveChecksum(chartName, outputDir, filepath.Base(archivePath)); err != nil {
		return err
	}

	slog.Info(
		"charts.packaged",
		slog.String("chart", chartName),
		slog.String("version", releaseVersion),
		slog.String("archive", filepath.Base(archivePath)),
	)

	return nil
}
