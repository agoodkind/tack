package audit

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	coreaudit "goodkind.io/tack/core/audit"
)

// PlanActorRedaction reports what RedactActorInOrg would erase.
//
// The preview leaves every payload intact.
//
//	ActorRedaction{}
func PlanActorRedaction(
	ctx context.Context,
	reader *Reader,
	redactor *Redactor,
	orgID uuid.UUID,
	actorID uuid.UUID,
) (coreaudit.ActorRedaction, error) {
	return redactActorInOrg(ctx, reader, redactor, orgID, actorID, false)
}

// RedactActorInOrg erases audit.pii payloads for actorID as an event actor
// or protected value subject within orgID.
//
// The hash chain covers references rather than payloads and remains valid
// after redaction. Redaction does not erase copies in audit.events_dlq,
// audit.event_assembly_parts, Kafka, or outbox rows.
//
//	ActorRedaction{}
func RedactActorInOrg(
	ctx context.Context,
	reader *Reader,
	redactor *Redactor,
	orgID uuid.UUID,
	actorID uuid.UUID,
) (coreaudit.ActorRedaction, error) {
	return redactActorInOrg(ctx, reader, redactor, orgID, actorID, true)
}

func redactActorInOrg(
	ctx context.Context,
	reader *Reader,
	redactor *Redactor,
	orgID uuid.UUID,
	actorID uuid.UUID,
	apply bool,
) (coreaudit.ActorRedaction, error) {
	if reader == nil {
		return coreaudit.ActorRedaction{}, errAuditRedactActorReaderRequired
	}

	if redactor == nil {
		return coreaudit.ActorRedaction{}, errAuditRedactActorRedactorRequired
	}

	result := coreaudit.ActorRedaction{
		OrgID:       orgID,
		ActorID:     actorID,
		PIIRefCount: 0,
		Unredacted:  0,
		Redacted:    0,
	}
	actorRefs, err := reader.PIIRefsForActor(ctx, orgID, actorID)
	if err != nil {
		return coreaudit.ActorRedaction{}, redactActorError(ctx, orgID, actorID, err)
	}

	subjectRefs, err := redactor.PIIRefsForSubject(ctx, orgID, actorID)
	if err != nil {
		return coreaudit.ActorRedaction{}, redactActorError(ctx, orgID, actorID, err)
	}

	refs := uniqueRefs(actorRefs, subjectRefs)
	result.PIIRefCount = len(refs)
	result.Unredacted, err = redactor.CountUnredacted(ctx, refs)
	if err != nil {
		return coreaudit.ActorRedaction{}, redactActorError(ctx, orgID, actorID, err)
	}

	if !apply {
		return result, nil
	}

	result.Redacted, err = redactor.RedactPIIRefs(ctx, refs)
	if err != nil {
		return coreaudit.ActorRedaction{}, redactActorError(ctx, orgID, actorID, err)
	}

	return result, nil
}

// uniqueRefs merges reference groups without duplicates and preserves the
// order of each reference's first occurrence.
func uniqueRefs(groups ...[]uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	refs := make([]uuid.UUID, 0)

	for _, group := range groups {
		for _, ref := range group {
			if seen[ref] {
				continue
			}

			seen[ref] = true
			refs = append(refs, ref)
		}
	}

	return refs
}

// redactActorError logs and wraps the failure with the actor and org IDs.
func redactActorError(ctx context.Context, orgID, actorID uuid.UUID, err error) error {
	slog.ErrorContext(
		ctx,
		"audit.redact_actor.failed",
		slog.String("org_id", orgID.String()),
		slog.String("actor_id", actorID.String()),
		slog.String("err", err.Error()),
	)

	return fmt.Errorf("redact actor %s in org %s: %w", actorID, orgID, err)
}
