package audit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/core/auditintent"
)

// ErrMissingMutationContext reports a missing or invalid audit operation for
// a database write.
var ErrMissingMutationContext = errors.New("the write requires an audit mutation context")

// uuidVersionTimeOrdered is the UUID version that encodes its creation time.
const uuidVersionTimeOrdered = 7

// WithMutationContext encodes operation and attaches it to ctx with
// auditintent.WithOperation.
//
// RequireMutationContext reads this operation unless a caller attaches a
// nearer slot.
//
//	operation -> encoded event -> context
func WithMutationContext(ctx context.Context, operation Event) (context.Context, error) {
	encoded, err := MarshalEvent(operation)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.mutation_context.encode_failed",
			slog.String("err", err.Error()),
		)

		return ctx, fmt.Errorf(
			"encode the audit operation %s: %w",
			operation.Context.OperationID,
			err,
		)
	}

	return auditintent.WithOperation(ctx, encoded), nil
}

// NewMutationOperation returns an operation with a new UUIDv7 operation ID
// and a start time equal to that ID's time.
//
// The operation ID identifies changes from this attempt.
//
//	OperationID: 01950000-0000-7000-8000-000000000001
func NewMutationOperation(actor Actor, source Source, tool string) (Event, error) {
	operationID, err := uuid.NewV7()
	if err != nil {
		slog.Error("audit.mutation_context.id_failed", slog.String("err", err.Error()))

		return Event{}, fmt.Errorf("create the audit operation ID: %w", err)
	}

	return operationEvent(
		actor,
		operationID,
		EventContext{
			OrgID:       uuid.Nil,
			WorkspaceID: uuid.Nil,
			ScopeID:     uuid.Nil,
			ParentID:    uuid.Nil,
			RequestID:   "",
			TraceID:     "",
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
		},
		nil,
	), nil
}

// RequireMutationContext reads the operation from the nearest slot on ctx.
// The slot stores an operation from WithMutationContext or
// auditintent.WithOperation, or an MCP tool call from auditintent.WithSlot.
// Without a slot, it reads the operator principal and UUIDv7 operation ID
// that the clispec command gate attaches.
//
// RequireMutationContext returns an error that wraps
// ErrMissingMutationContext when it cannot find an operation or the
// operation lacks an actor ID, a known actor kind, an operation ID, or a
// start time.
//
//	ErrMissingMutationContext
func RequireMutationContext(ctx context.Context) (Event, error) {
	operation, found, err := findMutationContext(ctx)
	if err != nil {
		return Event{}, err
	}

	if !found {
		return Event{}, missingMutationContext(
			ctx,
			"ctx does not contain an audit operation, an MCP tool slot, or an operator principal with an operation ID",
		)
	}

	switch {
	case operation.Actor.ID == uuid.Nil || ActorKindCode(operation.Actor.Type) == 0:
		return Event{}, missingMutationContext(
			ctx,
			"the operation does not have both an actor ID and a known actor kind",
		)
	case operation.Context.OperationID == uuid.Nil || operation.Context.StartedAt.IsZero():
		return Event{}, missingMutationContext(
			ctx,
			"the operation does not have both an operation ID and a start time",
		)
	}

	return operation, nil
}

// WithMutationTool reads the operation with RequireMutationContext and sets
// its tool name to tool.
//
// It attaches the operation to the returned context with
// WithMutationContext.
//
//	Tool: "create_issue"
func WithMutationTool(ctx context.Context, tool string) (context.Context, error) {
	operation, err := RequireMutationContext(ctx)
	if err != nil {
		return ctx, err
	}

	operation.Context.Tool = tool

	return WithMutationContext(ctx, operation)
}
