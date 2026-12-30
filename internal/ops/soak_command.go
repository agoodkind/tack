package ops

import (
	"context"
	"time"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
	"goodkind.io/tack/internal/datagen"
)

const (
	defaultDatagenSeed         = 245
	defaultDatagenSoakDuration = "30s"
	defaultDatagenSoakRate     = 5
)

var (
	qaGroup = &clispec.Group{
		Use:    "qa",
		Short:  "QA environment operations",
		Long:   "",
		Parent: opsGroup,
	}
	datagenGroup = &clispec.Group{
		Use:    "datagen",
		Short:  "Generate request-faithful QA data",
		Long:   "",
		Parent: qaGroup,
	}
)

type datagenSoakInput struct {
	clispec.InputMarker

	Duration string
	Rate     int
	MaxOps   int
	Scale    string
	Seed     int
	Commit   bool
}

type datagenSoakResult struct {
	clispec.ResultMarker

	Command       string `json:"command"`
	Seed          int64  `json:"seed"`
	DryRun        bool   `json:"dry_run"`
	StopReason    string `json:"stop_reason"`
	Operations    int    `json:"operations"`
	Created       int    `json:"created"`
	Updated       int    `json:"updated"`
	Relationships int    `json:"relationships"`
	Comments      int    `json:"comments"`
	Reads         int    `json:"reads"`
	// Searches counts answered tack_search calls; SearchesUnavailable counts
	// calls refused because public search is disabled.
	Searches            int                           `json:"searches"`
	SearchesUnavailable int                           `json:"searches_unavailable"`
	QuietOps            int                           `json:"quiet_ops"`
	SpikeOps            int                           `json:"spike_ops"`
	Elapsed             string                        `json:"elapsed"`
	Latency             []datagenSoakOperationLatency `json:"latency"`
}

// datagenSoakOperationLatency is the completed operation count and the
// minimum, nearest-rank p50 and p95, and maximum wall time of one soak
// operation kind.
type datagenSoakOperationLatency struct {
	Kind  string  `json:"kind"`
	Calls int     `json:"calls"`
	MinMs float64 `json:"min_ms"`
	P50Ms float64 `json:"p50_ms"`
	P95Ms float64 `json:"p95_ms"`
	MaxMs float64 `json:"max_ms"`
}

func soakLatencyResult(latencies []datagen.SoakOperationLatency) []datagenSoakOperationLatency {
	result := make([]datagenSoakOperationLatency, 0, len(latencies))
	for _, latency := range latencies {
		result = append(
			result,
			datagenSoakOperationLatency{
				Kind:  latency.Kind,
				Calls: latency.Calls,
				MinMs: float64(latency.Min) / float64(time.Millisecond),
				P50Ms: float64(latency.P50) / float64(time.Millisecond),
				P95Ms: float64(latency.P95) / float64(time.Millisecond),
				MaxMs: float64(latency.Max) / float64(time.Millisecond),
			},
		)
	}

	return result
}

func datagenSoakOp(factory *cli.Factory) clispec.Operation[datagenSoakInput] {
	return clispec.Operation[datagenSoakInput]{
		Name:     clispec.Name{Canonical: "soak", CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit:    audit.Spec{Verb: string(audit.VerbOpsDatagenSoak), Mutates: true},
		Group:    datagenGroup,
		Short:    "Run continuous bursty QA traffic through authenticated MCP calls",
		Long: "Defaults to a dry run. A zero duration runs until SIGINT or SIGTERM. " +
			"Pass --commit only in the same app environment required by seed.",
		Params: []clispec.Param[datagenSoakInput]{
			clispec.StringParam(
				"duration",
				"run duration; zero waits for a signal",
				defaultDatagenSoakDuration,
				false,
				func(input *datagenSoakInput, value string) { input.Duration = value },
			),
			clispec.IntParam(
				"rate",
				"target average operations per second",
				defaultDatagenSoakRate,
				func(input *datagenSoakInput, value int) { input.Rate = value },
			),
			clispec.IntParam(
				"max-ops",
				"hard operation cap; zero is unlimited",
				0,
				func(input *datagenSoakInput, value int) { input.MaxOps = value },
			),
			clispec.StringParam(
				"scale",
				"initial corpus scale",
				"small",
				false,
				func(input *datagenSoakInput, value string) { input.Scale = value },
			),
			clispec.IntParam(
				"seed",
				"deterministic operation seed",
				defaultDatagenSeed,
				func(input *datagenSoakInput, value int) { input.Seed = value },
			),
			clispec.BoolParam(
				"commit",
				"send writes after target validation",
				false,
				func(input *datagenSoakInput, value bool) { input.Commit = value },
			),
		},
		New: func() datagenSoakInput {
			return datagenSoakInput{
				InputMarker: clispec.InputMarker{},
				Duration:    defaultDatagenSoakDuration,
				Rate:        defaultDatagenSoakRate,
				MaxOps:      0,
				Scale:       "small",
				Seed:        defaultDatagenSeed,
				Commit:      false,
			}
		},
		Run: func(ctx context.Context, input datagenSoakInput, sink clispec.ResultSink) error {
			return runDatagenSoak(ctx, factory, input, sink)
		},
	}
}
