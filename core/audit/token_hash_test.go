package audit

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

// contextBeforeTokenID is EventContext as the writer marshaled it before
// f48a5a6 (TACK-502) added the token id.
type contextBeforeTokenID struct {
	OrgID       uuid.UUID `json:"org_id"`
	WorkspaceID uuid.UUID `json:"workspace_id,omitempty"`
	ScopeID     uuid.UUID `json:"scope_id,omitempty"`
	ParentID    uuid.UUID `json:"parent_id,omitempty"`
	RequestID   string    `json:"request_id,omitempty"`
	TraceID     string    `json:"trace_id,omitempty"`
	Source      Source    `json:"source"`
	Tool        string    `json:"tool,omitempty"`
	RPC         string    `json:"rpc,omitempty"`
	Reason      string    `json:"reason,omitempty"`
}

// contextWithOmitemptyTokenID reproduces encoding from f48a5a6 until TACK-514.
// omitempty does not omit a zero UUID array; that encoding included it explicitly.
type contextWithOmitemptyTokenID struct {
	contextBeforeTokenID

	APITokenID uuid.UUID `json:"api_token_id,omitempty"`
}

func contextBeforeTokenIDFrom(context EventContext) contextBeforeTokenID {
	return contextBeforeTokenID{
		OrgID:       context.OrgID,
		WorkspaceID: context.WorkspaceID,
		ScopeID:     context.ScopeID,
		ParentID:    context.ParentID,
		RequestID:   context.RequestID,
		TraceID:     context.TraceID,
		Source:      context.Source,
		Tool:        context.Tool,
		RPC:         context.RPC,
		Reason:      context.Reason,
	}
}

// chainTokenIDTestRows hashes each supplied context encoding and links every
// row to its predecessor.
func chainTokenIDTestRows(t *testing.T, rows []Row, contexts [][]byte) []Row {
	t.Helper()
	var prev []byte

	for i := range rows {
		rows[i].Seq = int64(i + 1)
		rows[i].PrevHash = prev
		rows[i].RowHash = hashTokenIDTestRow(t, rows[i], contexts[i])
		prev = rows[i].RowHash
	}

	return rows
}

func hashTokenIDTestRow(t *testing.T, row Row, contextJSON []byte) []byte {
	t.Helper()
	deltaJSON, err := json.Marshal(row.Delta)
	if err != nil {
		t.Fatal(err)
	}

	hash, err := HashRowForEvent(RowHashInput{
		Event: Event{
			Verb:           row.Action,
			EventID:        row.EventID,
			Actor:          Actor{Type: actorTypeFromCode(row.ActorKind), ID: row.ActorID},
			Entity:         Entity{Type: row.EntityKind, ID: row.EntityID},
			Context:        row.Context,
			Delta:          row.Delta,
			Outcome:        row.Outcome,
			Error:          row.Error,
			Extra:          row.Extra,
			OccurredAt:     row.EventTime,
			IdempotencyKey: row.IdempotencyKey,
		},
		EventID:     row.EventID,
		Shard:       row.Shard,
		Seq:         row.Seq,
		ContextJSON: contextJSON,
		DeltaJSON:   deltaJSON,
		LastHash:    row.PrevHash,
		Version:     row.HashVersion,
	})
	if err != nil {
		t.Fatal(err)
	}

	return hash
}

func tokenIDTestRow(orgID uuid.UUID, action string, version int16, tokenID uuid.UUID) Row {
	return Row{
		OrgID:      orgID,
		EventTime:  time.Now().UTC().Truncate(time.Microsecond),
		EventID:    uuid.Must(uuid.NewV7()),
		Shard:      1,
		ActorID:    uuid.Must(uuid.NewV7()),
		ActorKind:  1,
		Action:     action,
		Outcome:    OutcomeOK,
		EntityKind: "node",
		EntityID:   uuid.Must(uuid.NewV7()),
		Context: EventContext{
			OrgID:      orgID,
			RequestID:  "req-" + action,
			Source:     SourceMCP,
			APITokenID: tokenID,
		},
		HashVersion: version,
	}
}

// tokenIDTestContext defines the historical and current context encodings.
type tokenIDTestContext interface {
	contextBeforeTokenID | contextWithOmitemptyTokenID | EventContext
}

func marshalTokenIDTestContext[C tokenIDTestContext](t *testing.T, context C) []byte {
	t.Helper()
	encoded, err := json.Marshal(context)
	if err != nil {
		t.Fatal(err)
	}

	return encoded
}
