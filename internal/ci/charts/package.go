package charts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"helm.sh/helm/v4/pkg/action"
	"helm.sh/helm/v4/pkg/chart/loader"
	"helm.sh/helm/v4/pkg/cli"
	"helm.sh/helm/v4/pkg/cli/values"
	"helm.sh/helm/v4/pkg/getter"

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
// archive in outputDir, renders every CI fixture against that archive, and
// writes a matching .sha256 file.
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

	if err := renderFixtures(chartName, chartDir, archivePath); err != nil {
		return err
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

func renderFixtures(chartName, chartDir, archivePath string) error {
	fixtures, err := discoverFixtures(chartDir)
	if err != nil {
		return err
	}

	loadedArchive, err := loader.Load(archivePath)
	if err != nil {
		slog.Error(
			"charts.archive_load_failed",
			slog.String("archive", archivePath),
			slog.Any("error", err),
		)

		return fmt.Errorf("load packaged chart %s: %w", archivePath, err)
	}

	providers := getter.All(cli.New())

	for index, fixture := range fixtures {
		valueOpts := &values.Options{ValueFiles: fixture.files}

		mergedValues, err := valueOpts.MergeValues(providers)
		if err != nil {
			slog.Error(
				"charts.values_merge_failed",
				slog.String("chart", chartName),
				slog.String("fixture", fixture.name),
				slog.Any("error", err),
			)

			return fmt.Errorf("merge values for %s (%s): %w", chartName, fixture.name, err)
		}

		releaseName := chartName
		if index > 0 {
			releaseName = chartName + "-" + fixture.name
		}

		installer := action.NewInstall(action.NewConfiguration())
		installer.DryRunStrategy = action.DryRunClient
		installer.ReleaseName = releaseName
		installer.Namespace = defaultNamespace
		installer.Replace = true
		installer.IncludeCRDs = index == 0

		if _, err := installer.Run(loadedArchive, mergedValues); err != nil {
			slog.Error(
				"charts.render_failed",
				slog.String("chart", chartName),
				slog.String("fixture", fixture.name),
				slog.Any("error", err),
			)

			return fmt.Errorf("render %s (%s): %w", chartName, fixture.name, err)
		}
	}

	slog.Info(
		"charts.fixtures_rendered",
		slog.String("chart", chartName),
		slog.Int("fixtures", len(fixtures)),
	)

	return nil
}
