package charts

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	v2loader "helm.sh/helm/v4/pkg/chart/v2/loader"

	"goodkind.io/tack/internal/ci/image/environment"
)

const (
	githubOutputEnvVar   = "GITHUB_OUTPUT"
	outputDelimiter      = "TACK_CHART_REFERENCES_EOF"
	githubOutputPermBits = 0o600
	assetDirPermissions  = 0o755
	assetFilePermissions = 0o600
	checksumPermissions  = 0o600
)

var errMissingVersion = errors.New("chart metadata does not contain a string version")

func readRequiredEnv(name string) (string, error) {
	value, err := environment.Required(name)
	if err != nil {
		slog.Error("charts.env_missing", slog.String("variable", name), slog.Any("error", err))

		return "", fmt.Errorf("read %s: %w", name, err)
	}

	return value, nil
}

func readChartVersion(chartPath string) (string, error) {
	loaded, err := v2loader.Load(chartPath)
	if err != nil {
		slog.Error("charts.load_failed", slog.String("path", chartPath), slog.Any("error", err))

		return "", fmt.Errorf("load chart %s: %w", chartPath, err)
	}

	if loaded.Metadata == nil || loaded.Metadata.Version == "" {
		versionErr := fmt.Errorf("%w: %s", errMissingVersion, chartPath)
		slog.Error(
			"charts.version_missing",
			slog.String("path", chartPath),
			slog.Any("error", versionErr),
		)

		return "", versionErr
	}

	return loaded.Metadata.Version, nil
}

func writeRootFile(root *os.Root, relativePath string, contents []byte) error {
	parent := filepath.Dir(relativePath)
	if parent != "." {
		if err := root.MkdirAll(parent, assetDirPermissions); err != nil {
			slog.Error(
				"charts.dir_create_failed",
				slog.String("path", parent),
				slog.Any("error", err),
			)

			return fmt.Errorf("create directory %s: %w", parent, err)
		}
	}

	if err := root.WriteFile(relativePath, contents, assetFilePermissions); err != nil {
		slog.Error(
			"charts.asset_write_failed",
			slog.String("path", relativePath),
			slog.Any("error", err),
		)

		return fmt.Errorf("write file %s: %w", relativePath, err)
	}

	return nil
}

func closeRoot(root *os.Root, directory string) {
	if err := root.Close(); err != nil {
		slog.Error(
			"charts.root_close_failed",
			slog.String("directory", directory),
			slog.Any("error", err),
		)
	}
}

func writeArchiveChecksum(chartName, outputDir, archiveName string) error {
	root, err := os.OpenRoot(outputDir)
	if err != nil {
		slog.Error(
			"charts.output_open_failed",
			slog.String("dir", outputDir),
			slog.Any("error", err),
		)

		return fmt.Errorf("open output directory %s: %w", outputDir, err)
	}
	defer closeRoot(root, outputDir)

	archiveBytes, err := root.ReadFile(archiveName)
	if err != nil {
		slog.Error(
			"charts.archive_read_failed",
			slog.String("archive", archiveName),
			slog.Any("error", err),
		)

		return fmt.Errorf("read packaged archive %s: %w", archiveName, err)
	}

	sum := sha256.Sum256(archiveBytes)
	line := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), archiveName)
	checksumName := chartName + shaFileExtension

	if err := root.WriteFile(checksumName, []byte(line), checksumPermissions); err != nil {
		slog.Error(
			"charts.checksum_write_failed",
			slog.String("path", checksumName),
			slog.Any("error", err),
		)

		return fmt.Errorf("write checksum file %s: %w", checksumName, err)
	}

	return nil
}

func writePushOutputs(stdout io.Writer, references string) error {
	if _, err := io.WriteString(stdout, references); err != nil {
		slog.Error("charts.stdout_write_failed", slog.Any("error", err))

		return fmt.Errorf("write chart references to stdout: %w", err)
	}

	outputPath, err := environment.Required(githubOutputEnvVar)
	if errors.Is(err, environment.ErrUnset) || outputPath == "" {
		return nil
	}

	if err != nil {
		slog.Error("charts.output_env_failed", slog.Any("error", err))

		return fmt.Errorf("read %s: %w", githubOutputEnvVar, err)
	}

	file, err := os.OpenFile(outputPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, githubOutputPermBits)
	if err != nil {
		slog.Error(
			"charts.output_open_failed",
			slog.String("path", outputPath),
			slog.Any("error", err),
		)

		return fmt.Errorf("open %s: %w", outputPath, err)
	}

	block := fmt.Sprintf("references<<%s\n%s%s\n", outputDelimiter, references, outputDelimiter)
	if _, err := io.WriteString(file, block); err != nil {
		_ = file.Close()
		slog.Error(
			"charts.output_write_failed",
			slog.String("path", outputPath),
			slog.Any("error", err),
		)

		return fmt.Errorf("write %s: %w", outputPath, err)
	}

	if err := file.Close(); err != nil {
		slog.Error(
			"charts.output_close_failed",
			slog.String("path", outputPath),
			slog.Any("error", err),
		)

		return fmt.Errorf("close %s: %w", outputPath, err)
	}

	return nil
}
