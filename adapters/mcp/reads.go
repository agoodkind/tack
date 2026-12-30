package mcp

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/telemetry"
)

// refusalWriteTimeout bounds the write after an access denial.
const refusalWriteTimeout = 30 * time.Second

// recordingUnavailableBody is the response body when the server cannot
// save a read event.
const recordingUnavailableBody = `{"error":"audit recording unavailable"}`

// requestRead contains the identity and timing of the read events for one
// request. The recorder saves one event for each organization in orgIDs.
// httpMethod and requestPath contain the checked HTTP method and request
// path. selection contains the normalized arguments that an authenticated
// read supplied.
type requestRead struct {
	operation   requestOperation
	operationID uuid.UUID
	startedAt   time.Time
	actor       audit.Actor
	orgIDs      []uuid.UUID
	requestID   string
	traceID     string
	httpMethod  string
	requestPath string
	selection   *audit.ReadSelection
}

// newRequestRead creates a requestRead with a new operation ID, the
// unauthenticated actor,
// and the system organization.
func newRequestRead(
	ctx context.Context,
	request *http.Request,
	operation requestOperation,
) requestRead {
	operationID := uuid.Must(uuid.NewV7())

	return requestRead{
		operation:   operation,
		operationID: operationID,
		startedAt:   clock.Now().UTC(),
		actor:       unauthenticatedActor(ctx),
		orgIDs:      []uuid.UUID{audit.SystemOrgID()},
		requestID:   telemetry.RequestID(ctx),
		traceID:     telemetry.TraceID(ctx),
		httpMethod:  checkedMethod(request.Method),
		requestPath: checkedPath(request.URL.Path),
		selection:   nil,
	}
}

// events builds one record per organization for an attempt or refusal.
func (read requestRead) events(decision audit.OutcomeDetails) []audit.Event {
	operation := read.operation
	name := string(operation.verb)

	events := make([]audit.Event, 0, len(read.orgIDs))
	for _, orgID := range read.orgIDs {
		eventID := uuid.Must(uuid.NewV7())
		target := audit.Target{
			Kind:         audit.TargetKindResource,
			NodeType:     "",
			Reference:    "",
			Name:         name,
			URI:          operation.route,
			RelationType: "",
			ID:           uuid.Nil,
			SourceID:     uuid.Nil,
			TargetID:     uuid.Nil,
		}
		class := audit.OperationRead
		if operation.mutation && read.actor.Type != audit.ActorUnauthenticated {
			class = audit.OperationDatabaseChange
			target = mutationTarget(operation.verb, operation.selection, target)
		}

		template := audit.Event{
			Verb:    string(operation.verb),
			EventID: eventID,
			Actor:   read.actor,
			Entity: audit.Entity{
				Type:       target.Kind,
				NodeType:   "",
				ID:         uuid.Nil,
				Identifier: "",
				Name:       name,
			},
			Context: audit.EventContext{
				OrgID:              orgID,
				WorkspaceID:        uuid.Nil,
				ScopeID:            uuid.Nil,
				ParentID:           uuid.Nil,
				RequestID:          read.requestID,
				TraceID:            read.traceID,
				Source:             operation.source,
				Tool:               operation.tool,
				RPC:                operation.method,
				Reason:             "",
				AuditFormatVersion: audit.AuditFormatComplete,
				OperationClass:     class,
				Phase:              audit.PhaseAttempt,
				OperationID:        read.operationID,
				StartedAt:          read.startedAt,
				Target:             &target,
				Selection:          read.selection,
				HTTPMethod:         read.httpMethod,
				RequestPath:        read.requestPath,
			},
			Delta:          nil,
			Outcome:        audit.OutcomeAttempted,
			Error:          nil,
			IdempotencyKey: "",
			OccurredAt:     read.startedAt,
			Extra:          nil,
		}
		if decision.Outcome != "" {
			template.Context.Phase = audit.PhaseRead
			template.Context.CompletedAt = clock.Now().UTC()
			template.Outcome = decision.Outcome
			template.Error = &audit.EventError{
				Code:    decision.FailureCode,
				Message: decision.FailureMessage,
			}
		}

		events = append(events, template)
	}

	return events
}
