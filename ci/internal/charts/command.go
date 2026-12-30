// Package charts implements OCI Helm chart preparation, linting, packaging,
// pushing, and GitHub release annotation.
package charts

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"github.com/spf13/cobra"
)

const (
	commandName      = "ci-charts"
	chartsRootDir    = "deploy/charts"
	flagChart        = "chart"
	flagSHA          = "sha"
	flagOut          = "out"
	flagDir          = "dir"
	flagRegistry     = "registry"
	defaultNamespace = "default"
)

var (
	publishedCharts = []string{
		"tack",
		"tack-tidb",
		"tidb-operator",
		"tack-kafka",
		"tack-foundationdb",
		"foundationdb-operator",
		"tack-opensearch",
		"tack-seaweedfs-backup",
	}
	errUsage        = errors.New("usage: ci-charts lint|package|push|annotate-release")
	errUnknownChart = errors.New("chart name is not in the published chart list")
)

// Run executes the ci-charts CLI and returns any command error.
//
// Example:
//
//	if err := charts.Run(); err != nil {
//		os.Exit(1)
//	}
func Run() error {
	if err := NewCommand().Execute(); err != nil {
		slog.Error("ci-charts.execute_failed", slog.Any("err", err))

		return fmt.Errorf("execute ci-charts: %w", err)
	}

	return nil
}

// NewCommand returns the ci-charts root command with subcommands for linting,
// packaging, pushing, and annotating Tack Helm chart releases.
//
// Example:
//
//	if err := charts.NewCommand().Execute(); err != nil {
//		slog.Error("ci-charts.failed", slog.String("error", err.Error()))
//		os.Exit(1)
//	}
func NewCommand() *cobra.Command {
	root := &cobra.Command{
		Use:           commandName,
		Short:         "Manage Tack OCI Helm charts in CI",
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(*cobra.Command, []string) error {
			return errUsage
		},
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.AddCommand(
		newLintCommand(),
		newPackageCommand(),
		newPushCommand(),
		newAnnotateReleaseCommand(),
	)

	return root
}

func newLintCommand() *cobra.Command {
	var chartName string

	command := &cobra.Command{
		Use:   "lint",
		Short: "Prepare upstream assets and lint a Helm chart",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return Lint(cmd.Context(), chartName)
		},
	}
	command.Flags().StringVar(&chartName, flagChart, "", "Chart directory name under deploy/charts")

	return command
}

func newPackageCommand() *cobra.Command {
	var (
		chartName string
		commitSHA string
		outputDir string
	)

	command := &cobra.Command{
		Use:   "package",
		Short: "Prepare, package, and checksum a Helm chart archive",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return Package(cmd.Context(), chartName, commitSHA, outputDir)
		},
	}
	command.Flags().StringVar(&chartName, flagChart, "", "Chart directory name under deploy/charts")
	command.Flags().StringVar(
		&commitSHA,
		flagSHA,
		"",
		"40-character Git commit SHA for chart versioning",
	)
	command.Flags().StringVar(
		&outputDir,
		flagOut,
		"",
		"Output directory for the packaged archive and checksum",
	)

	return command
}

func newPushCommand() *cobra.Command {
	var (
		artifactDir string
		registryURL string
	)

	command := &cobra.Command{
		Use:   "push",
		Short: "Verify and push packaged Helm charts to an OCI registry",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return Push(cmd.Context(), artifactDir, registryURL, cmd.OutOrStdout())
		},
	}
	command.Flags().StringVar(
		&artifactDir,
		flagDir,
		"",
		"Directory containing chart archives and .sha256 files",
	)
	command.Flags().StringVar(
		&registryURL,
		flagRegistry,
		"",
		"Target OCI registry prefix such as oci://ghcr.io/owner",
	)

	return command
}

func newAnnotateReleaseCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "annotate-release",
		Short: "Record container image and OCI Helm chart digests in GitHub release notes",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return AnnotateRelease(cmd.Context())
		},
	}
}

func resolveChartsRoot() string {
	root := chartsRootDir
	if _, err := os.Stat(root); err != nil {
		parentRoot := filepath.Join("..", chartsRootDir)
		if _, parentErr := os.Stat(parentRoot); parentErr == nil {
			root = parentRoot
		}
	}

	return root
}

func resolveChartDir(chartName string) (string, error) {
	if !slices.Contains(publishedCharts, chartName) {
		err := fmt.Errorf("%w: %q", errUnknownChart, chartName)
		slog.Error("charts.chart_rejected", slog.String("chart", chartName), slog.Any("error", err))

		return "", err
	}

	return filepath.Join(resolveChartsRoot(), chartName), nil
}
