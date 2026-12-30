package ops

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
	"goodkind.io/tack/internal/datagen"
)

// runDatagenSearch writes the created fixture identities to its result
// when preparation fails.
func runDatagenSearch(
	ctx context.Context,
	factory *cli.Factory,
	input datagenSearchInput,
	sink clispec.ResultSink,
) error {
	if err := validateDatagenSearchInput(input); err != nil {
		slog.ErrorContext(ctx, "qa.datagen.search_input_refused", slog.String("err", err.Error()))

		return err
	}

	// Endpoint option checks precede verification because both verifiers
	// create fixture data.
	var endpoints []string
	if input.Endpoints != "" {
		parsed, err := parseDatagenSearchEndpoints(input)
		if err != nil {
			return err
		}

		endpoints = parsed
	}

	if !input.Commit {
		if err := datagen.ValidateTarget(factory.Cfg); err != nil {
			slog.ErrorContext(ctx, "qa.datagen.search_refused", slog.String("err", err.Error()))

			return fmt.Errorf("qa datagen search: %w", err)
		}
	}

	result := datagenSearchResult{
		ResultMarker: clispec.ResultMarker{},
		Command:      "ops.qa.datagen.search",
		DryRun:       !input.Commit,
		Verified:     false,
		Manifest:     nil,
		Cohort:       nil,
		Search:       nil,
	}
	var runError error
	switch {
	case !input.Commit:
	case input.PrepareOnly:
		corpus, err := os.ReadFile(input.Corpus)
		if err != nil {
			slog.ErrorContext(
				ctx,
				"qa.datagen.corpus_read_failed",
				slog.String("err", err.Error()),
				slog.String("path", input.Corpus),
			)

			return fmt.Errorf("qa datagen search: read corpus %q: %w", input.Corpus, err)
		}

		prepared, err := datagen.PrepareSearchManifest(ctx, factory.Cfg, int64(input.Seed), corpus)
		result.Manifest, runError = &prepared, err
	case input.VerifyCohort:
		prepared, cohort, err := datagen.VerifySearchCohort(ctx, factory.Cfg, int64(input.Seed))
		result.Manifest, result.Cohort, result.Verified, runError = &prepared, &cohort, cohort.Verified, err
		if runError == nil && !cohort.Verified {
			runError = errCohortNotVerified
		}
	default:
		verification, err := datagen.VerifySearch(ctx, factory.Cfg)
		if err != nil {
			slog.ErrorContext(ctx, "qa.datagen.search_failed", slog.String("err", err.Error()))

			return fmt.Errorf("qa datagen search: %w", err)
		}

		result.Search = &verification
		if endpoints != nil {
			if err := verifyDatagenSearchEndpoints(ctx, factory, endpoints); err != nil {
				return err
			}
		}

		result.Verified = true
	}

	if err := clispec.WriteJSONValue(ctx, sink, result); err != nil {
		slog.ErrorContext(ctx, "qa.datagen.search_result_failed", slog.String("err", err.Error()))

		return fmt.Errorf("qa datagen search: %w", err)
	}

	if runError != nil {
		slog.ErrorContext(
			ctx,
			"qa.datagen.search_preparation_failed",
			slog.String("err", runError.Error()),
		)

		return fmt.Errorf("qa datagen search: %w", runError)
	}

	return nil
}

func verifyDatagenSearchEndpoints(
	ctx context.Context,
	factory *cli.Factory,
	endpoints []string,
) error {
	client := &http.Client{Timeout: datagenSearchTwoProcessTimeout}
	if err := datagen.VerifySearchTwoProcess(ctx, factory.Cfg, endpoints, client); err != nil {
		slog.ErrorContext(
			ctx,
			"qa.datagen.search_two_process_failed",
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("qa datagen search: %w", err)
	}

	return nil
}
