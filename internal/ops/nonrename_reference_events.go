package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/response"
	"goodkind.io/tack/core/telemetry"
)

func referenceRepairCounterEvent(
	ctx context.Context,
	principal audit.OperatorPrincipal,
	counter ReferenceCounterSeed,
	occurredAt time.Time,
) (audit.Event, error) {
	key := referenceRepairCounterKeyPrefix + counter.Key + ":" + strconv.FormatInt(
		counter.Value,
		10,
	)

	return referenceRepairEvent(
		ctx,
		audit.VerbOpsRepairReferenceUniqueness,
		principal,
		counter.OrgID,
		key,
		audit.Entity{
			Type:       referenceRepairCounterEntity,
			NodeType:   "",
			ID:         uuid.NewSHA1(referenceRepairAuditNamespace, []byte(counter.Key)),
			Identifier: counter.Key,
			Name:       "",
		},
		referenceRepairExtra{
			Class:        "counter seeds",
			From:         "",
			To:           "",
			CounterKey:   counter.Key,
			CounterValue: counter.Value,
			TemplateName: "",
		},
		occurredAt,
	)
}

func referenceRepairKeyEvent(
	ctx context.Context,
	principal audit.OperatorPrincipal,
	key ReferenceKeyWrite,
	occurredAt time.Time,
) (audit.Event, error) {
	identity := referenceRepairKeyKeyPrefix + key.NodeID.String() + ":" + key.TemplateName + ":" + key.Encoded

	return referenceRepairEvent(
		ctx,
		audit.VerbOpsRepairReferenceUniqueness,
		principal,
		key.OrgID,
		identity,
		audit.Entity{
			Type:       referenceRepairNodeEntity,
			NodeType:   key.NodeType,
			ID:         key.NodeID,
			Identifier: key.Encoded,
			Name:       "",
		},
		referenceRepairExtra{
			Class:        "reference keys",
			From:         "",
			To:           "",
			CounterKey:   "",
			CounterValue: 0,
			TemplateName: key.TemplateName,
		},
		occurredAt,
	)
}

// referenceRepairEvent derives its event ID from the recorded change.
// Repeating an unchanged report uses the same ID and preserves one ledger row.
func referenceRepairEvent(
	ctx context.Context,
	verb audit.Verb,
	principal audit.OperatorPrincipal,
	orgID uuid.UUID,
	idempotencyKey string,
	entity audit.Entity,
	extra referenceRepairExtra,
	occurredAt time.Time,
) (audit.Event, error) {
	encoded, err := json.Marshal(extra)
	if err != nil {
		wrapped := fmt.Errorf("encode repaired %s event: %w", extra.Class, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"repair.reference_uniqueness.extra_encode_failed",
			slog.String("err", wrapped.Error()),
		)

		return audit.Event{}, wrapped
	}

	correlation := response.FromContext(ctx)

	return audit.Event{
		Verb:    string(verb),
		EventID: uuid.NewSHA1(referenceRepairAuditNamespace, []byte(idempotencyKey)),
		Actor: audit.Actor{
			Type:          principal.ActorType(),
			ID:            principal.ID,
			Email:         principal.Email,
			Name:          principal.Name,
			SessionID:     "",
			IP:            "",
			UserAgent:     "",
			RequestID:     correlation.RequestID,
			APITokenLabel: "",
		},
		Entity: entity,
		Context: audit.EventContext{
			OrgID:       orgID,
			WorkspaceID: uuid.Nil,
			ScopeID:     uuid.Nil,
			ParentID:    uuid.Nil,
			RequestID:   correlation.RequestID,
			TraceID:     correlation.TraceID,
			Source:      audit.SourceSystem,
			Tool:        "",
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
		Delta:          nil,
		Outcome:        audit.OutcomeOK,
		Error:          nil,
		IdempotencyKey: idempotencyKey,
		OccurredAt:     occurredAt.UTC(),
		Extra:          encoded,

		Protected: nil,
	}, nil
}
