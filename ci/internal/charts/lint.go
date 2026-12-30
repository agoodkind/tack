package charts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"helm.sh/helm/v4/pkg/action"
	"helm.sh/helm/v4/pkg/chart/v2/lint/support"
	"helm.sh/helm/v4/pkg/cli"
	"helm.sh/helm/v4/pkg/cli/values"
	"helm.sh/helm/v4/pkg/getter"
)

const (
	fixturesDirName = "fixtures"
	baseValuesName  = "values.yaml"
)

var (
	errLintFailed     = errors.New("helm chart lint failed")
	errMissingFixture = errors.New("chart fixture values.yaml is required")
)

// Lint prepares upstream dependencies for chartName and runs Helm lint using
// the chart fixture under deploy/charts/fixtures/<chart>/values.yaml.
//
// Example:
//
//	if err := charts.Lint(ctx, "tack"); err != nil {
//		return err
//	}
func Lint(ctx context.Context, chartName string) error {
	chartDir, err := resolveChartDir(chartName)
	if err != nil {
		return err
	}

	if err := Prepare(ctx, chartName); err != nil {
		return err
	}

	fixturePath, err := resolveFixturePath(chartName)
	if err != nil {
		return err
	}

	providers := getter.All(cli.New())
	valueOpts := &values.Options{ValueFiles: []string{fixturePath}}

	mergedValues, err := valueOpts.MergeValues(providers)
	if err != nil {
		slog.Error(
			"charts.values_merge_failed",
			slog.String("chart", chartName),
			slog.String("fixture", fixturePath),
			slog.Any("error", err),
		)

		return fmt.Errorf("merge values for %s (%s): %w", chartName, fixturePath, err)
	}

	linter := action.NewLint()
	linter.Namespace = defaultNamespace
	result := linter.Run([]string{chartDir}, mergedValues)

	if err := checkLintResult(chartName, result); err != nil {
		return err
	}

	slog.Info("charts.lint_completed", slog.String("chart", chartName))

	return nil
}

func resolveFixturePath(chartName string) (string, error) {
	fixturePath := filepath.Join(resolveChartsRoot(), fixturesDirName, chartName, baseValuesName)

	if _, err := os.Stat(fixturePath); err != nil {
		missingErr := fmt.Errorf("%w: %s", errMissingFixture, fixturePath)
		slog.Error(
			"charts.fixture_missing",
			slog.String("path", fixturePath),
			slog.Any("error", missingErr),
		)

		return "", missingErr
	}

	return fixturePath, nil
}

func checkLintResult(chartName string, result *action.LintResult) error {
	var failure error

	for _, message := range result.Messages {
		if message.Severity >= support.ErrorSev {
			slog.Error(
				"charts.lint_error",
				slog.String("chart", chartName),
				slog.String("path", message.Path),
				slog.Any("error", message.Err),
			)
			failure = errors.Join(failure, message.Err)
		}
	}

	for _, lintErr := range result.Errors {
		slog.Error("charts.lint_error", slog.String("chart", chartName), slog.Any("error", lintErr))
		failure = errors.Join(failure, lintErr)
	}

	if failure != nil {
		return fmt.Errorf("%w (%s): %w", errLintFailed, chartName, failure)
	}

	return nil
}
