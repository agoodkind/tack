package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
)

// ActProvenance identifies the operator behind a write recorded as a product
// user. The user's ledger row includes this provenance in its hash and
// records the user as its actor. The provenance records the operator, grant,
// and reason for the change (TACK-424). OperatorID and OperatorEmail
// identify the accountable person. When an agent made the change for that
// person, the Agent fields identify the agent service and its session.
type ActProvenance struct {
	OperatorID     uuid.UUID `json:"operator_id"`
	OperatorEmail  string    `json:"operator_email,omitempty"`
	GrantID        uuid.UUID `json:"grant_id"`
	Reason         string    `json:"reason"`
	AgentName      string    `json:"agent_name,omitempty"`       //exhaustruct:optional
	AgentID        uuid.UUID `json:"agent_id,omitzero"`          //exhaustruct:optional
	AgentSessionID string    `json:"agent_session_id,omitempty"` //exhaustruct:optional
}

type provenanceKey struct{}

// WithActProvenance stores the operator provenance in ctx for staged state
// changes.
//
// A staged change can read the operator identity from the child context.
//
//	operator -> context -> staged change
func WithActProvenance(ctx context.Context, provenance ActProvenance) context.Context {
	return context.WithValue(ctx, provenanceKey{}, provenance)
}

// ActProvenanceFromContext returns the provenance attached to ctx, if any.
//
// The flag distinguishes a missing value from an attached record.
//
//	ActProvenance{}, false
func ActProvenanceFromContext(ctx context.Context) (ActProvenance, bool) {
	provenance, ok := ctx.Value(provenanceKey{}).(ActProvenance)

	return provenance, ok
}

// actAsExtra is the Extra payload of a row written on a user's behalf.
type actAsExtra struct {
	ActAs ActProvenance `json:"act_as"`
}

// stagedExtra returns the act-as provenance from ctx as an Extra payload.
// It returns nil when ctx does not include provenance.
func stagedExtra(ctx context.Context) (json.RawMessage, error) {
	provenance, ok := ActProvenanceFromContext(ctx)
	if !ok {
		return nil, nil
	}

	encoded, err := json.Marshal(actAsExtra{ActAs: provenance})
	if err != nil {
		slog.ErrorContext(ctx, "audit.provenance_encode_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("encode act-as provenance: %w", err)
	}

	return encoded, nil
}

// stagedSource returns SourceOperator when an operator acts as the user.
// Otherwise, it returns SourceMCP.
func stagedSource(ctx context.Context) Source {
	if _, ok := ActProvenanceFromContext(ctx); ok {
		return SourceOperator
	}

	return SourceMCP
}
