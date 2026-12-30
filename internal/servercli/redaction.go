package servercli

import (
	"context"
	"fmt"
	"log/slog"

	"goodkind.io/tack/core/audit"
	auditadapter "goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

type auditRedactActorInput struct {
	clispec.InputMarker

	Org     string
	ActorID string
}

// auditRedactActorOp declares GDPR erasure of one actor's PII within one org.
// Without --execute, the command reports the plan but does not erase PII or
// record erasure. With --execute, the audit choke-point records intent and
// outcome under audit.pii_redacted around the erasure.
func auditRedactActorOp(factory *cli.Factory) clispec.Operation[auditRedactActorInput] {
	return clispec.Operation[auditRedactActorInput]{
		Name:     clispec.Name{Canonical: "redact-actor", CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit: audit.Spec{
			Atomic:                     false,
			Reads:                      false,
			CreatesAuditInfrastructure: false,
			Class:                      "",
			Targets:                    nil,
			SafeInput:                  nil,
			Verb:                       string(audit.VerbAuditPIIRedacted),
			Mutates:                    true,
		},
		Group:   auditGroup,
		Aliases: nil,
		Hidden:  false,
		Short:   "Erase the audit PII payloads of one actor within one org",
		Long: "Without --execute, the command counts audit.pii rows eligible for erasure " +
			"but does not erase them. With --execute, it sets the actor's PII payload to null " +
			"without changing ledger rows, their hash chain, or events in other orgs.",
		Examples: nil,
		Args:     nil,
		Params: []clispec.Param[auditRedactActorInput]{
			clispec.StringParam(
				"org",
				"org_id (UUID)",
				"",
				true,
				func(in *auditRedactActorInput, v string) { in.Org = v },
			),
			clispec.StringParam(
				"actor-id",
				"actor_id (UUID) for PII erasure",
				"",
				true,
				func(in *auditRedactActorInput, v string) { in.ActorID = v },
			),
		},
		New: func() auditRedactActorInput {
			return auditRedactActorInput{InputMarker: clispec.InputMarker{}, Org: "", ActorID: ""}
		},
		DryRun: func(ctx context.Context, in auditRedactActorInput, sink clispec.ResultSink) error {
			return runAuditRedactActor(ctx, factory, in, sink, false)
		},
		Run: func(ctx context.Context, in auditRedactActorInput, sink clispec.ResultSink) error {
			return runAuditRedactActor(ctx, factory, in, sink, true)
		},
	}
}

func runAuditRedactActor(
	ctx context.Context,
	factory *cli.Factory,
	input auditRedactActorInput,
	sink clispec.ResultSink,
	apply bool,
) error {
	orgID, err := parseAuditUUID(ctx, "audit redact-actor", "--org", input.Org)
	if err != nil {
		return err
	}

	actorID, err := parseAuditUUID(ctx, "audit redact-actor", "--actor-id", input.ActorID)
	if err != nil {
		return err
	}

	reader, err := openAuditReader(ctx, factory, "audit redact-actor")
	if err != nil {
		return err
	}
	defer reader.Close()
	redactor, err := openAuditRedactor(ctx, factory.Cfg)
	if err != nil {
		slog.ErrorContext(ctx, "audit.redactor_open_failed", slog.String("err", err.Error()))

		return fmt.Errorf("audit redact-actor: redactor: %w", err)
	}
	defer redactor.Close()

	var redaction audit.ActorRedaction
	if apply {
		redaction, err = auditadapter.RedactActorInOrg(ctx, reader, redactor, orgID, actorID)
	} else {
		redaction, err = auditadapter.PlanActorRedaction(ctx, reader, redactor, orgID, actorID)
	}

	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.redact_actor_failed",
			slog.String("org_id", orgID.String()),
			slog.String("actor_id", actorID.String()),
			slog.Bool("apply", apply),
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("audit redact-actor: %w", err)
	}

	if err := clispec.WriteJSONValue(
		ctx,
		sink,
		newAuditRedactActorResult(redaction, !apply),
	); err != nil {
		slog.ErrorContext(ctx, "audit.redact_actor_render_failed", slog.String("err", err.Error()))

		return fmt.Errorf("audit redact-actor: render report: %w", err)
	}

	return nil
}

func newAuditRedactActorResult(redaction audit.ActorRedaction, dryRun bool) auditRedactActorResult {
	return auditRedactActorResult{
		ResultMarker: clispec.ResultMarker{},

		Command:     "audit.redact_actor",
		DryRun:      dryRun,
		OrgID:       redaction.OrgID,
		ActorID:     redaction.ActorID,
		PIIRefCount: redaction.PIIRefCount,
		Unredacted:  redaction.Unredacted,
		Redacted:    redaction.Redacted,
	}
}
