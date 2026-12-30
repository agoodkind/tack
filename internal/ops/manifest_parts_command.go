package ops

import (
	"context"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

const (
	// auditManifestPartsCommand identifies the command in errors and logs.
	auditManifestPartsCommand = "ops audit manifest-parts"
)

// auditManifestPartsInput stores the flag values that the audit event
// records as safe input.
type auditManifestPartsInput struct {
	clispec.InputMarker

	Org            string `json:"org"`
	EventID        string `json:"event_id"`
	VerifyPayloads bool   `json:"verify_payloads,omitempty"`
}

// auditManifestPartsResult represents the command's JSON result.
type auditManifestPartsResult struct {
	clispec.ResultMarker

	Command   string                   `json:"command"`
	OrgID     uuid.UUID                `json:"org_id"`
	EventID   uuid.UUID                `json:"event_id"`
	PartCount int                      `json:"part_count"`
	Parts     []auditManifestPartEntry `json:"parts"`
}

// auditManifestPartEntry represents one part index and digest in the JSON
// result.
type auditManifestPartEntry struct {
	Index  uint32 `json:"index"`
	Digest string `json:"digest"`
}

type auditManifestVerificationResult struct {
	clispec.ResultMarker

	Command      string                     `json:"command"`
	OrgID        uuid.UUID                  `json:"org_id"`
	EventID      uuid.UUID                  `json:"event_id"`
	Verification audit.ManifestVerification `json:"verification"`
}

// auditManifestPartsOp declares the command in the ops audit group.
func auditManifestPartsOp(factory *cli.Factory) clispec.Operation[auditManifestPartsInput] {
	return clispec.Operation[auditManifestPartsInput]{
		Name:     clispec.Name{Canonical: "manifest-parts", CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit:    auditManifestPartsSpec(),
		Group:    auditOpsGroup,
		Aliases:  nil,
		Hidden:   false,
		Short:    "Print audit event part indexes and digests.",
		Long: "Read part indexes and digests without printing payloads. A part count of " +
			"0 applies only to the org in --org and exits successfully. With " +
			"--verify-payloads, check each payload and the declared manifest root and " +
			"count. This check does not verify a signature. Run the command through " +
			"the audit-ops service.",
		Examples: nil,
		Args:     nil,
		Params: []clispec.Param[auditManifestPartsInput]{
			clispec.StringParam(
				"org",
				"UUID of the org that owns the audit event.",
				"",
				true,
				func(in *auditManifestPartsInput, v string) { in.Org = v },
			),
			clispec.StringParam(
				"event-id",
				"UUID of the audit event.",
				"",
				true,
				func(in *auditManifestPartsInput, v string) { in.EventID = v },
			),
			clispec.BoolParam(
				"verify-payloads",
				"Verify stored manifest payloads against the event declaration.",
				false,
				func(in *auditManifestPartsInput, v bool) { in.VerifyPayloads = v },
			),
		},
		New: func() auditManifestPartsInput {
			return auditManifestPartsInput{
				InputMarker:    clispec.InputMarker{},
				Org:            "",
				EventID:        "",
				VerifyPayloads: false,
			}
		},
		Run: func(ctx context.Context, in auditManifestPartsInput, sink clispec.ResultSink) error {
			return runAuditManifestParts(ctx, factory, in, sink)
		},

		DryRun: nil,
	}
}
