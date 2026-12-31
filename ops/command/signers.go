package command

import (
	"context"
	"fmt"
	"log/slog"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/runtime/cli"
	"goodkind.io/tack/runtime/clispec"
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
		Short:   "Check audit signatures and report unauthorized signers",
		Long: "Use an audit reader login to check audit.notarizations. " +
			"List allowed signers in AUDIT_VALID_SIGNERS or pass --signers. " +
			"Tack reports unauthorized signers and their claimed hosts, then fails.\n\n" +
			"To verify signatures, Tack derives a public key from a local Ed25519 private key. " +
			"Specify its PEM file with AUDIT_SIGNING_KEY_PATH or --pub. " +
			"By default, signatures from other allowed keys fail verification. " +
			"Pass --allow-unverified to accept those signatures without checking them.",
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
				"Ed25519 private key file in PEM format (overrides AUDIT_SIGNING_KEY_PATH)",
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
