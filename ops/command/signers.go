package command

import (
	"context"
	"fmt"
	"log/slog"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/ops/cli"
	"goodkind.io/tack/ops/clispec"
)

type auditSignersInput struct {
	clispec.InputMarker

	All             bool
	Since           string
	Until           string
	Signers         string
	Pub             string
	AllowUnverified bool
}

// auditSignersResult reports the audit.notarizations signer check.
type auditSignersResult struct {
	clispec.ResultMarker

	Command string             `json:"command"`
	Report  audit.SignerReport `json:"report"`
}

func auditSignersOp(factory *cli.Factory) clispec.Operation[auditSignersInput] {
	return clispec.Operation[auditSignersInput]{
		DryRun: nil,

		Name:     clispec.Name{Canonical: "signers", CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit: audit.Spec{
			Mutates:                    false,
			Atomic:                     false,
			CreatesAuditInfrastructure: false,
			Class:                      "",
			Targets:                    nil,
			SafeInput:                  nil,
			Verb:                       string(audit.VerbAuditSignersVerified),
			Reads:                      true,
		},
		Group:   auditGroup,
		Aliases: nil,
		Hidden:  false,
		Short:   "Check every notarization against the valid signer set and report any signed outside it",
		Long: "Run through the app service, which mounts the signing key and configures the signer set. " +
			"The command reads audit.notarizations through the reader role. It reports rows " +
			"with signing keys outside the set, including their claimed hosts, and fails. " +
			"It verifies signatures under the local key. Rows under other allowed keys fail " +
			"unless --allow-unverified accepts them without signature verification. " +
			"The command requires both a signer set from AUDIT_VALID_SIGNERS or --signers " +
			"and a key from AUDIT_SIGNING_KEY_PATH or --pub.",
		Examples: nil,
		Args:     nil,
		Params: []clispec.Param[auditSignersInput]{
			clispec.StringParam(
				"since",
				"include checkpoints at or after this RFC3339 time (requires --until)",
				"",
				false,
				func(in *auditSignersInput, v string) { in.Since = v },
			),
			clispec.StringParam(
				"until",
				"exclude checkpoints at or after this RFC3339 time (requires --since)",
				"",
				false,
				func(in *auditSignersInput, v string) { in.Until = v },
			),
			clispec.BoolParam(
				"all",
				"check all checkpoints in one snapshot instead of a time range",
				false,
				func(in *auditSignersInput, v bool) { in.All = v },
			),
			clispec.StringParam(
				"signers",
				"comma-separated signer identifiers; overrides AUDIT_VALID_SIGNERS",
				"",
				false,
				func(in *auditSignersInput, v string) { in.Signers = v },
			),
			clispec.StringParam(
				"pub",
				"PEM path to the local ed25519 key (defaults to AUDIT_SIGNING_KEY_PATH)",
				"",
				false,
				func(in *auditSignersInput, v string) { in.Pub = v },
			),
			clispec.BoolParam(
				"allow-unverified",
				"accept rows for allowed signers other than the local signer",
				false,
				func(in *auditSignersInput, v bool) { in.AllowUnverified = v },
			),
		},
		New: func() auditSignersInput {
			var input auditSignersInput

			return input
		},
		Run: runAuditSigners(factory),
	}
}

func runAuditSigners(
	factory *cli.Factory,
) func(context.Context, auditSignersInput, clispec.ResultSink) error {
	return func(ctx context.Context, input auditSignersInput, sink clispec.ResultSink) error {
		window, err := input.window()
		if err != nil {
			return err
		}

		set, err := auditSignerSet(ctx, factory.Cfg, input.Signers)
		if err != nil {
			return err
		}

		if !set.Configured() {
			// Require a signer set before opening the reader.
			// An empty set rejects all rows; skipping the check accepts all rows.
			slog.ErrorContext(
				ctx,
				"audit.signers_no_set",
				slog.String("err", audit.ErrNoSignerSet.Error()),
			)

			return fmt.Errorf("audit signers: %w", audit.ErrNoSignerSet)
		}

		localPub, err := auditLocalPublicKey(ctx, factory.Cfg, input.Pub)
		if err != nil {
			return err
		}

		reader, err := openAuditReader(ctx, factory, "audit signers")
		if err != nil {
			return err
		}
		defer reader.Close()
		report, err := reader.VerifySigners(
			ctx,
			audit.SignerCheck{
				Set:                   set,
				LocalPub:              localPub,
				SignerWindow:          window,
				AcknowledgeUnverified: input.AllowUnverified,
			},
		)
		if err != nil {
			slog.ErrorContext(ctx, "audit.signers_failed", slog.String("err", err.Error()))

			return fmt.Errorf("audit signers: %w", err)
		}

		if writeErr := clispec.WriteJSONValue(
			ctx,
			sink,
			auditSignersResult{
				ResultMarker: clispec.ResultMarker{},
				Command:      "audit.signers",
				Report:       *report,
			},
		); writeErr != nil {
			slog.ErrorContext(
				ctx,
				"audit.signers_render_failed",
				slog.String("err", writeErr.Error()),
			)

			return fmt.Errorf("audit signers: render report: %w", writeErr)
		}

		// Print the report before returning a failing verdict for automation.
		if verdictErr := report.Err(); verdictErr != nil {
			slog.ErrorContext(ctx, "audit.signers_rejected", slog.String("err", verdictErr.Error()))

			return fmt.Errorf("audit signers: %w", verdictErr)
		}

		return nil
	}
}
