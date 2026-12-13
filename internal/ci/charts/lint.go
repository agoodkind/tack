package charts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"helm.sh/helm/v4/pkg/action"
	"helm.sh/helm/v4/pkg/chart/v2/lint/support"
	"helm.sh/helm/v4/pkg/cli"
	"helm.sh/helm/v4/pkg/cli/values"
	"helm.sh/helm/v4/pkg/getter"
)

const (
	ciFixturesDir  = "ci"
	baseValuesName = "values.yaml"
	yamlExtension  = ".yaml"
)

var (
	errLintFailed     = errors.New("helm chart lint failed")
	errMissingFixture = errors.New("chart ci/values.yaml fixture is required")
)

type fixtureSet struct {
	name  string
	files []string
}

// Lint prepares upstream dependencies for chartName and runs Helm lint across
// ci/values.yaml and each overlay fixture under ci/.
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

	fixtures, err := discoverFixtures(chartDir)
	if err != nil {
		return err
	}

	providers := getter.All(cli.New())

	for _, fixture := range fixtures {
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

		linter := action.NewLint()
		linter.Namespace = defaultNamespace
		result := linter.Run([]string{chartDir}, mergedValues)

		if err := checkLintResult(chartName, fixture.name, result); err != nil {
			return err
		}
	}

	slog.Info(
		"charts.lint_completed",
		slog.String("chart", chartName),
		slog.Int("fixtures", len(fixtures)),
	)

	return nil
}

func checkLintResult(chartName, fixtureName string, result *action.LintResult) error {
	var failure error

	for _, message := range result.Messages {
		if message.Severity >= support.ErrorSev {
			slog.Error(
				"charts.lint_error",
				slog.String("chart", chartName),
				slog.String("fixture", fixtureName),
				slog.String("path", message.Path),
				slog.Any("error", message.Err),
			)
			failure = errors.Join(failure, message.Err)
		}
	}

	for _, lintErr := range result.Errors {
		slog.Error(
			"charts.lint_error",
			slog.String("chart", chartName),
			slog.String("fixture", fixtureName),
			slog.Any("error", lintErr),
		)
		failure = errors.Join(failure, lintErr)
	}

	if failure != nil {
		return fmt.Errorf("%w (%s/%s): %w", errLintFailed, chartName, fixtureName, failure)
	}

	return nil
}

func discoverFixtures(chartDir string) ([]fixtureSet, error) {
	ciDir := filepath.Join(chartDir, ciFixturesDir)

	entries, err := os.ReadDir(ciDir)
	if err != nil {
		slog.Error("charts.fixtures_read_failed", slog.String("dir", ciDir), slog.Any("error", err))

		return nil, fmt.Errorf("read fixtures directory %s: %w", ciDir, err)
	}

	basePath := filepath.Join(ciDir, baseValuesName)
	baseFound := false
	overlays := make([]string, 0, len(entries))

	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != yamlExtension {
			continue
		}

		if entry.Name() == baseValuesName {
			baseFound = true

			continue
		}

		overlays = append(overlays, entry.Name())
	}

	if !baseFound {
		missingErr := fmt.Errorf("%w: %s", errMissingFixture, basePath)
		slog.Error(
			"charts.fixture_missing",
			slog.String("path", basePath),
			slog.Any("error", missingErr),
		)

		return nil, missingErr
	}

	slices.Sort(overlays)

	fixtures := make([]fixtureSet, 0, 1+len(overlays))
	fixtures = append(
		fixtures,
		fixtureSet{
			name:  "values",
			files: []string{basePath},
		},
	)

	for _, overlay := range overlays {
		name := overlay[:len(overlay)-len(yamlExtension)]
		fixtures = append(
			fixtures,
			fixtureSet{
				name:  name,
				files: []string{basePath, filepath.Join(ciDir, overlay)},
			},
		)
	}

	return fixtures, nil
}
