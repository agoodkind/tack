package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/core/auditintent"
	"goodkind.io/tack/core/telemetry"
)

// findMutationContext reads the operation from the nearest slot on ctx, or
// from the operator principal and operation ID when ctx does not have a
// slot.
func findMutationContext(ctx context.Context) (Event, bool, error) {
	if encoded := auditintent.Operation(ctx); encoded != nil {
		var operation Event
		if err := json.Unmarshal(encoded, &operation); err != nil {
			slog.ErrorContext(
				ctx,
				"audit.mutation_context.decode_failed",
				slog.String("err", err.Error()),
			)

			return operation, false, fmt.Errorf("decode the attached audit operation: %w", err)
		}

		return operation, true, nil
	}

	if auditintent.Attached(ctx) {
		operation, err := slotOperation(ctx)

		return operation, err == nil, err
	}

	principal, hasPrincipal := OperatorPrincipalFromContext(ctx)
	opID, hasOpID := ctx.Value(opIDKey{}).(uuid.UUID)
	if !hasPrincipal || !hasOpID {
		var none Event

		return none, false, nil
	}

	if opID.Version() != uuidVersionTimeOrdered {
		return Event{}, false, missingMutationContext(
			ctx,
			"the operator command operation ID is not a UUIDv7",
		)
	}

	actor := Actor{
		Type:          principal.ActorType(),
		ID:            principal.ID,
		Email:         principal.Email,
		Name:          principal.Name,
		SessionID:     principal.SessionID,
		IP:            "",
		UserAgent:     "",
		RequestID:     telemetry.RequestID(ctx),
		APITokenLabel: "",
	}

	return operationEvent(actor, opID, requestContext(ctx, SourceSystem, ""), nil), true, nil
}

// slotOperation builds an operation from the nearest MCP tool or act-as slot
// on ctx. It sets ParentOperationID to the operator command's operation ID
// when that ID exists and differs from the slot's operation ID.
func slotOperation(ctx context.Context) (Event, error) {
	operationID, err := auditintent.OperationID(ctx)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.mutation_context.slot_failed",
			slog.String("err", err.Error()),
		)

		return Event{}, fmt.Errorf("create the audit slot operation ID: %w", err)
	}

	extra, err := stagedExtra(ctx)
	if err != nil {
		return Event{}, err
	}

	actor := Actor{
		Type:          ActorUser,
		ID:            auditintent.Actor(ctx),
		Email:         "",
		Name:          "",
		SessionID:     "",
		IP:            "",
		UserAgent:     "",
		RequestID:     telemetry.RequestID(ctx),
		APITokenLabel: "",
	}
	eventContext := requestContext(ctx, stagedSource(ctx), auditintent.Tool(ctx))
	scope := ScopeFromContext(ctx)
	eventContext.OrgID, eventContext.WorkspaceID = scope.OrgID, scope.WorkspaceID
	eventContext.ScopeID, eventContext.ParentID = scope.ScopeID, scope.ParentID
	operation := operationEvent(actor, operationID, eventContext, extra)
	if parentID, ok := ctx.Value(opIDKey{}).(uuid.UUID); ok && parentID != operationID {
		operation.Context.ParentOperationID = parentID
	}

	return operation, nil
}

func requestContext(ctx context.Context, source Source, tool string) EventContext {
	return EventContext{
		OrgID:       uuid.Nil,
		WorkspaceID: uuid.Nil,
		ScopeID:     uuid.Nil,
		ParentID:    uuid.Nil,
		RequestID:   telemetry.RequestID(ctx),
		TraceID:     telemetry.TraceID(ctx),
		Source:      source,
		Tool:        tool,
		RPC:         "",
		Reason:      "",

		APITokenID:         uuid.UUID{},
		CommitVersion:      "",
		AuditFormatVersion: 0,
		OperationClass:     "",
		Phase:              "",
		OperationID:        uuid.UUID{},
		ParentOperationID:  uuid.UUID{},
		StartedAt:          time.Time{},
		CompletedAt:        time.Time{},
		Target:             nil,
		Read:               nil,
		CommittedSteps:     nil,
		Selection:          nil,
		HTTPMethod:         "",
		RequestPath:        "",
	}
}

// operationEvent returns the operation event for actor and operationID. The
// start time is the time that the UUIDv7 operationID encodes.
func operationEvent(
	actor Actor,
	operationID uuid.UUID,
	eventContext EventContext,
	extra []byte,
) Event {
	seconds, nanoseconds := operationID.Time().UnixTime()
	eventContext.OperationID = operationID
	eventContext.StartedAt = time.Unix(seconds, nanoseconds).UTC()

	return Event{
		Verb:           "",
		EventID:        uuid.Nil,
		Actor:          actor,
		Entity:         Entity{Type: "", NodeType: "", ID: uuid.Nil, Identifier: "", Name: ""},
		Context:        eventContext,
		Delta:          nil,
		Outcome:        "",
		Error:          nil,
		IdempotencyKey: "",
		OccurredAt:     eventContext.StartedAt,
		Extra:          extra,
	}
}

func missingMutationContext(ctx context.Context, reason string) error {
	err := fmt.Errorf("%w: %s", ErrMissingMutationContext, reason)
	slog.ErrorContext(ctx, "audit.mutation_context.missing", slog.String("err", err.Error()))

	return err
}
