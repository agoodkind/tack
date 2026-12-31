package ops

import (
	"context"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/runtime/cli"
	"goodkind.io/tack/runtime/clispec"
)

type datagenSeedInput struct {
	clispec.InputMarker

	Scale          string
	Seed           int
	Commit         bool
	RedactAuditPII bool
}

type datagenSeedResult struct {
	clispec.ResultMarker

	Command    string `json:"command"`
	Scale      string `json:"scale"`
	Seed       int64  `json:"seed"`
	DryRun     bool   `json:"dry_run"`
	ToolCalls  int64  `json:"tool_calls"`
	Created    int    `json:"created"`
	Reused     int    `json:"reused"`
	Workspaces int    `json:"workspaces"`
	Projects   int    `json:"projects"`
	Issues     int    `json:"issues"`
	// AuditConsumerOffsets is the `ops audit consumer-offsets` report read
	// after a committed seed. It is nil after a dry run.
	AuditConsumerOffsets *auditConsumerOffsetsReport `json:"audit_consumer_offsets,omitempty"`
	// LedgerVerbs is the row count of each host-only ledger verb, read after
	// a committed seed. It is nil after a dry run.
	LedgerVerbs *datagenLedgerVerbsReport `json:"ledger_verbs,omitempty"`
	// SearchAccessVerbs reports each access rollout and rollback verb's row
	// count after a committed seed. It is nil after a dry run.
	SearchAccessVerbs *datagenLedgerVerbsReport `json:"search_access_verbs,omitempty"`
	// SearchSettingsVerbs reports the row count of the ops search settings
	// verb after a committed seed. It is nil after a dry run.
	SearchSettingsVerbs *datagenLedgerVerbsReport `json:"search_settings_verbs,omitempty"`
	// CommitOrder reports node row counts, commit version counts, and repeated
	// commit versions for the generated organizations after a committed seed.
	// It is nil after a dry run.
	CommitOrder *datagenCommitOrderReport `json:"commit_order,omitempty"`
	// ManifestVerification reports the generated read manifest verification.
	ManifestVerification *datagenManifestVerificationReport `json:"manifest_verification,omitempty"`
}

func datagenSeedOp(factory *cli.Factory) clispec.Operation[datagenSeedInput] {
	return clispec.Operation[datagenSeedInput]{
		Name:     clispec.Name{Canonical: "seed", CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit:    audit.Spec{Verb: string(audit.VerbOpsDatagenSeed), Mutates: true},
		Group:    datagenGroup,
		Short:    "Generate deterministic QA data through authenticated MCP calls",
		Long: "By default, tack-ops previews QA data. In Docker Compose, use app-ops " +
			"to connect to FoundationDB.\n\nPass --execute and --commit only on QA or local " +
			"targets with audit database access. Add --redact-audit-pii to redact " +
			"personal information from one generated actor’s audit records.",
		Params: []clispec.Param[datagenSeedInput]{
			clispec.StringParam(
				"scale",
				"data volume: small, medium, or large",
				"small",
				false,
				func(input *datagenSeedInput, value string) { input.Scale = value },
			),
			clispec.IntParam(
				"seed",
				"deterministic content seed",
				defaultDatagenSeed,
				func(input *datagenSeedInput, value int) { input.Seed = value },
			),
			clispec.BoolParam(
				"commit",
				"send writes after target validation",
				false,
				func(input *datagenSeedInput, value bool) { input.Commit = value },
			),
			clispec.BoolParam(
				"redact-audit-pii",
				"erase one generated actor's audit PII through the host redaction path",
				false,
				func(input *datagenSeedInput, value bool) { input.RedactAuditPII = value },
			),
		},
		New: func() datagenSeedInput {
			return datagenSeedInput{
				InputMarker:    clispec.InputMarker{},
				Scale:          "small",
				Seed:           defaultDatagenSeed,
				Commit:         false,
				RedactAuditPII: false,
			}
		},
		Run: func(
			ctx context.Context,
			input datagenSeedInput,
			sink clispec.ResultSink,
		) error {
			return runDatagenSeed(ctx, factory, input, sink)
		},
	}
}
