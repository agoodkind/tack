package ops

import (
	"context"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

const defaultDatagenSearchMixedBurstWrites = 200

type datagenSearchMixedInput struct {
	clispec.InputMarker

	Rate        int
	WriteRate   int
	Duration    string
	Concurrency int
	Seed        int
	Commit      bool
	Endpoints   string
	BurstWrites int
	CatchUp     string
	Rebuild     bool
	MaxWallTime string
	Metadata    int
	Moves       int
}

func datagenSearchMixedOp(factory *cli.Factory) clispec.Operation[datagenSearchMixedInput] {
	return clispec.Operation[datagenSearchMixedInput]{
		Name:     clispec.Name{Canonical: "search_mixed", CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit:    audit.Spec{Verb: string(audit.VerbOpsDatagenSoak), Mutates: true},
		Group:    datagenGroup,
		Short: "Measure search during concurrent writes, an ingestion burst, permission changes, and an optional index " +
			"rebuild.",
		Long:   datagenSearchMixedHelp,
		Params: datagenSearchMixedParams(),
		New: func() datagenSearchMixedInput {
			return datagenSearchMixedInput{
				InputMarker: clispec.InputMarker{},
				Rate:        0,
				WriteRate:   0,
				Duration:    defaultDatagenSearchLoadDuration,
				Concurrency: defaultDatagenSearchLoadConcurrency,
				Seed:        defaultDatagenSeed,
				Commit:      false,
				Endpoints:   "",
				BurstWrites: defaultDatagenSearchMixedBurstWrites,
				CatchUp:     "",
				Rebuild:     false,
				MaxWallTime: defaultDatagenSearchMaxWallTime,
				Metadata:    0,
				Moves:       0,
			}
		},
		Run: func(ctx context.Context, input datagenSearchMixedInput, sink clispec.ResultSink) error {
			return runDatagenSearchMixed(ctx, factory, input, sink)
		},
	}
}

func datagenSearchMixedParams() []clispec.Param[datagenSearchMixedInput] {
	return []clispec.Param[datagenSearchMixedInput]{
		clispec.IntParam(
			"rate",
			"Set the offered number of first-page public tack_search calls per minute.",
			0,
			func(input *datagenSearchMixedInput, value int) { input.Rate = value },
		),
		clispec.IntParam(
			"write-rate",
			"Set the number of scheduled issue writes per minute.",
			0,
			func(input *datagenSearchMixedInput, value int) { input.WriteRate = value },
		),
		clispec.StringParam(
			"duration",
			"Set the duration of the search and write schedules.",
			defaultDatagenSearchLoadDuration,
			false,
			func(input *datagenSearchMixedInput, value string) { input.Duration = value },
		),
		clispec.IntParam(
			"concurrency",
			"Set the maximum number of concurrent load searches.",
			defaultDatagenSearchLoadConcurrency,
			func(input *datagenSearchMixedInput, value int) { input.Concurrency = value },
		),
		clispec.IntParam(
			"seed",
			"Set the seed for generated identities and search queries.",
			defaultDatagenSeed,
			func(input *datagenSearchMixedInput, value int) { input.Seed = value },
		),
		clispec.BoolParam(
			"commit",
			"Execute public searches and issue writes.",
			false,
			func(input *datagenSearchMixedInput, value bool) { input.Commit = value },
		),
		clispec.StringParam(
			"endpoints",
			"Send every public call over HTTP to the deployed Tack processes at these comma-separated base URLs. "+
				"Without this flag, the command uses an in-process runtime.",
			"",
			false,
			func(input *datagenSearchMixedInput, value string) { input.Endpoints = value },
		),
		clispec.IntParam(
			"burst-writes",
			"Set the number of issues that the ingestion burst creates.",
			defaultDatagenSearchMixedBurstWrites,
			func(input *datagenSearchMixedInput, value int) { input.BurstWrites = value },
		),
		clispec.StringParam(
			"catch-up",
			"Set a positive duration to limit the wait for pending search work after writes end. Leave empty or set "+
				"0s to wait until that work finishes or --max-wall-time, SIGINT, SIGTERM, or the end of the parent "+
				"context stops the run.",
			"",
			false,
			func(input *datagenSearchMixedInput, value string) { input.CatchUp = value },
		),
		clispec.BoolParam(
			"rebuild",
			"Begin one full index rebuild after the ingestion burst.",
			false,
			func(input *datagenSearchMixedInput, value bool) { input.Rebuild = value },
		),
		clispec.StringParam(
			"max-wall-time",
			"Set the longest time before the command stops loads and writes, counted from command start.",
			defaultDatagenSearchMaxWallTime,
			false,
			func(input *datagenSearchMixedInput, value string) { input.MaxWallTime = value },
		),
		clispec.IntParam(
			"metadata-writes",
			"Set the number of scheduled writes that enable search for values under excluded property definitions.",
			0,
			func(input *datagenSearchMixedInput, value int) { input.Metadata = value },
		),
		clispec.IntParam(
			"moves",
			"Set the number of scheduled writes that move an issue to a project in another workspace.",
			0,
			func(input *datagenSearchMixedInput, value int) { input.Moves = value },
		),
	}
}
