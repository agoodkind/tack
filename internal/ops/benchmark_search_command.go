package ops

import (
	"context"
	"errors"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
	"goodkind.io/tack/internal/datagen"
)

type datagenSearchInput struct {
	clispec.InputMarker

	Commit       bool
	PrepareOnly  bool
	VerifyCohort bool
	Seed         int
	Corpus       string
	Endpoints    string
}

type datagenSearchResult struct {
	clispec.ResultMarker

	Command  string                            `json:"command"`
	DryRun   bool                              `json:"dry_run"`
	Verified bool                              `json:"verified"`
	Manifest *datagen.SearchManifest           `json:"manifest,omitempty"`
	Cohort   *datagen.SearchCohortVerification `json:"cohort,omitempty"`
	// Search reports the warning case and relevance probe after a verified
	// committed run. Dry runs and runs with --prepare-only or --verify-cohort
	// do not include this field.
	Search *datagen.SearchVerification `json:"search,omitempty"`
}

var errCohortNotVerified = errors.New("at least one manifest case did not pass")

func datagenSearchOp(factory *cli.Factory) clispec.Operation[datagenSearchInput] {
	return clispec.Operation[datagenSearchInput]{
		Name:     clispec.Name{Canonical: "search", CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit:    audit.Spec{Verb: string(audit.VerbOpsDatagenSearch), Mutates: true},
		Group:    datagenGroup,
		Short:    "Verify public search with an isolated opaque organization",
		Long: "Defaults to a dry run that validates the QA or local target. " +
			"Pass --commit to verify a fixture when public search is enabled. " +
			"A verified committed run reports the property warning case and the target rank for each relevance probe query. " +
			"Pass --prepare-only --commit with --seed and --corpus to export fixture IDs " +
			"without search requests; public search may remain disabled. " +
			"Pass --verify-cohort --commit with a positive --seed to prepare a cohort from the embedded corpus. " +
			"The command calls public tack_search to check every manifest case.",
		Params: []clispec.Param[datagenSearchInput]{
			clispec.BoolParam(
				"commit",
				"create the search fixture and verify it after target validation",
				false,
				func(input *datagenSearchInput, value bool) { input.Commit = value },
			),
			clispec.BoolParam(
				"prepare-only",
				"create isolated fixture nodes without enabling or calling public search",
				false,
				func(input *datagenSearchInput, value bool) { input.PrepareOnly = value },
			),
			clispec.BoolParam(
				"verify-cohort",
				"Prepare a cohort from the embedded corpus with --commit and a positive --seed. Check every manifest "+
					"case with public tack_search.",
				false,
				func(input *datagenSearchInput, value bool) { input.VerifyCohort = value },
			),
			clispec.IntParam(
				"seed",
				"existing QA workspace seed for fixture preparation",
				0,
				func(input *datagenSearchInput, value int) { input.Seed = value },
			),
			clispec.StringParam(
				"corpus",
				"approved semantic corpus JSON file for fixture preparation",
				"",
				false,
				func(input *datagenSearchInput, value string) { input.Corpus = value },
			),
			clispec.StringParam(
				"endpoints",
				"comma-separated MCP base URLs of two Tack processes; alternates one search session between them after "+
					"verification",
				"",
				false,
				func(input *datagenSearchInput, value string) { input.Endpoints = value },
			),
		},
		New: func() datagenSearchInput {
			return datagenSearchInput{
				InputMarker:  clispec.InputMarker{},
				Commit:       false,
				PrepareOnly:  false,
				VerifyCohort: false,
				Seed:         0,
				Corpus:       "",
				Endpoints:    "",
			}
		},
		Run: func(ctx context.Context, input datagenSearchInput, sink clispec.ResultSink) error {
			return runDatagenSearch(ctx, factory, input, sink)
		},
	}
}

var (
	errCohortOptions = errors.New(
		"qa datagen search: --verify-cohort conflicts with --prepare-only or a nonempty --corpus",
	)
	errCohortSeed = errors.New(
		"qa datagen search: --verify-cohort requires --seed greater than 0",
	)
	errCohortCommit       = errors.New("qa datagen search: --verify-cohort requires --commit")
	errPreparationOptions = errors.New(
		"qa datagen search: --prepare-only requires --seed greater than 0 and a nonempty --corpus",
	)
	errPreparationRequired = errors.New(
		"qa datagen search: --corpus and --seed without --verify-cohort require --prepare-only",
	)
	errCohortEndpoints = errors.New(
		"qa datagen search: endpoints conflict with --verify-cohort",
	)
	errEndpointOptions = errors.New(
		"qa datagen search: endpoints require --commit without --prepare-only",
	)
)

func validateDatagenSearchInput(input datagenSearchInput) error {
	if input.VerifyCohort && (input.PrepareOnly || input.Corpus != "") {
		return errCohortOptions
	}

	if input.VerifyCohort && input.Seed <= 0 {
		return errCohortSeed
	}

	if input.VerifyCohort && !input.Commit {
		return errCohortCommit
	}

	if input.PrepareOnly && (input.Seed <= 0 || input.Corpus == "") {
		return errPreparationOptions
	}

	if !input.PrepareOnly && !input.VerifyCohort && (input.Seed != 0 || input.Corpus != "") {
		return errPreparationRequired
	}

	if input.Endpoints != "" && input.VerifyCohort {
		return errCohortEndpoints
	}

	if input.Endpoints != "" && (!input.Commit || input.PrepareOnly) {
		return errEndpointOptions
	}

	return nil
}
