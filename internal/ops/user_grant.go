// user_grant.go is the recording half of the act-as command: the grant row
// written as the operator before the write, and the write itself made as the
// user with the operator's provenance staged on its row (TACK-424).

package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/auditintent"
	"goodkind.io/tack/core/auth"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/response"
	"goodkind.io/tack/core/service"
)

// recordActAsGrant writes the grant row as the operator, on the target org,
// before the write it authorizes.
func recordActAsGrant(
	ctx context.Context,
	outbox audit.OutboxWriter,
	principal audit.OperatorPrincipal,
	grant actAsGrantExtra,
) error {
	encoded, err := json.Marshal(grant)
	if err != nil {
		slog.ErrorContext(ctx, "act_as.grant_encode_failed", slog.String("err", err.Error()))

		return fmt.Errorf("encode the act-as grant: %w", err)
	}

	eventID, err := uuid.NewV7()
	if err != nil {
		slog.ErrorContext(ctx, "act_as.grant_event_id_failed", slog.String("err", err.Error()))

		return fmt.Errorf("generate the act-as grant event id: %w", err)
	}

	correlation := response.FromContext(ctx)
	event := audit.Event{
		Verb:    string(audit.VerbOpsActAsGrant),
		EventID: eventID,
		Actor: audit.Actor{
			Type:          principal.ActorType(),
			ID:            principal.ID,
			Email:         principal.Email,
			Name:          principal.Name,
			SessionID:     principal.SessionID,
			IP:            "",
			UserAgent:     "",
			RequestID:     correlation.RequestID,
			APITokenLabel: "",
		},
		Entity: audit.Entity{
			Type:       "user",
			NodeType:   "",
			ID:         grant.TargetUserID,
			Identifier: grant.TargetEmail,
			Name:       "",
		},
		Context: audit.EventContext{
			OrgID:       grant.OrgID,
			WorkspaceID: uuid.Nil,
			ScopeID:     uuid.Nil,
			ParentID:    grant.ParentID,
			RequestID:   correlation.RequestID,
			TraceID:     correlation.TraceID,
			Source:      audit.SourceOperator,
			Tool:        actAsTool,
			RPC:         "",
			Reason:      grant.Reason,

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
		IdempotencyKey: "",
		OccurredAt:     clock.Now().UTC(),
		Extra:          encoded,

		Protected: nil,
	}
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), actAsRecordTimeout)
	defer cancel()
	if err := outbox.WriteOutbox(recordCtx, event); err != nil {
		slog.ErrorContext(ctx, "act_as.grant_record_failed", slog.String("err", err.Error()))

		return fmt.Errorf("act-as grant recording failed; the product write did not run: %w", err)
	}

	return nil
}

// actAsCreated is what createAsUser reports back.
type actAsCreated struct {
	nodeID       uuid.UUID
	rowCommitted bool
}

// createAsUser makes the write with the user as the actor and the operator's
// provenance staged on the row, the same way the MCP wrapper stages a user's
// own write: the store commits the row inside the create transaction.
func createAsUser(
	ctx context.Context,
	nodes actAsNodeCreator,
	target actAsTarget,
	input actAsCreateInput,
	provenance audit.ActProvenance,
) (actAsCreated, error) {
	ctx = auth.WithUser(ctx, target.user.ID)
	ctx = audit.WithScopeBuilder(ctx)
	audit.SetScopeFields(
		ctx,
		audit.Scope{
			OrgID:       target.orgID,
			WorkspaceID: uuid.Nil,
			ScopeID:     uuid.Nil,
			ParentID:    target.parentID,
		},
	)
	ctx = auditintent.WithSlot(ctx, actAsTool, target.user.ID)
	ctx = audit.WithActProvenance(ctx, provenance)
	created, err := nodes.Create(
		ctx,
		service.CreateInput{
			ParentID:               target.parentID,
			ScopeID:                uuid.Nil,
			NodeTypeKey:            strings.TrimSpace(input.NodeType),
			Name:                   strings.TrimSpace(input.Name),
			Props:                  nil,
			Relationships:          nil,
			ActorID:                target.user.ID,
			IdempotencyKey:         "",
			IdempotencyFingerprint: "",
			IdempotencySource:      "",
		},
	)
	if err != nil {
		slog.ErrorContext(ctx, "act_as.create_failed", slog.String("err", err.Error()))

		return actAsCreated{
			nodeID:       uuid.Nil,
			rowCommitted: false,
		}, fmt.Errorf("create %s as %s: %w", input.NodeType, target.user.Email, err)
	}

	return actAsCreated{nodeID: created.View.ID, rowCommitted: auditintent.Committed(ctx)}, nil
}
