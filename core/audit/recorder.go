// Package audit defines the Recorder contract for evidence of state changes
// and reads. Audit records provide legal evidence; structured slog records
// support operations. Both records remain required and independent.
package audit

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Recorder accepts an audit event for durable storage in production or
// capture in tests. Implementations provide hash chaining, sequence allocation,
// and durability for the verb class. State-change verbs commit synchronously
// with the operation; read verbs may batch using a write-ahead log.
type Recorder interface {
	Record(ctx context.Context, ev Event) error
}

// Event defines the canonical audit record fields for JSON serialization.
type Event struct {
	Verb string `json:"verb"`
	// EventID identifies the event. The producer assigns it at the recording
	// call site and derives the Kafka partition shard from it. The consumer
	// reuses it for the chain row and idempotency index. Preserve this identity
	// during redelivery to reconstruct the same row.
	EventID        uuid.UUID       `json:"event_id"`
	Actor          Actor           `json:"actor"`
	Entity         Entity          `json:"entity"`
	Context        EventContext    `json:"context"`
	Delta          *Delta          `json:"delta,omitempty"`
	Outcome        Outcome         `json:"outcome"`
	Error          *EventError     `json:"error,omitempty"`
	IdempotencyKey string          `json:"idempotency_key,omitempty"`
	OccurredAt     time.Time       `json:"occurred_at"`
	Extra          json.RawMessage `json:"extra,omitempty"`
	// Protected supplies JSON values for delta references. Writers store these
	// values in audit.pii and omit them from ledger rows and row hashes.
	Protected []ProtectedValue `json:"protected,omitempty" exhaustruct:"optional"`
}

// Actor identifies who triggered the event. Personal data fields (Email, Name,
// IP, UA) record event-time snapshots. Redaction erases them in audit.pii
// (TACK-178).
type Actor struct {
	Type          ActorType `json:"type"`
	ID            uuid.UUID `json:"id"`
	Email         string    `json:"email,omitempty"`
	Name          string    `json:"name,omitempty"`
	SessionID     string    `json:"session_id,omitempty"`
	IP            string    `json:"ip,omitempty"`
	UserAgent     string    `json:"ua,omitempty"`
	RequestID     string    `json:"request_id,omitempty"`
	APITokenLabel string    `json:"api_token_label,omitempty"`
}

type ActorType string

const (
	ActorUser    ActorType = "user"
	ActorService ActorType = "service"
	ActorSystem  ActorType = "system"
	ActorToken   ActorType = "api_token"
	// ActorOperator is a human running an operator command against the
	// deployment itself, not a product user acting through the API.
	ActorOperator ActorType = "operator"
	// ActorUnauthenticated identifies the actor of a request that failed before
	// authentication. The event uses a nil actor ID and the system org.
	ActorUnauthenticated ActorType = "unauthenticated"
)

// Entity is the target of the event. NodeType is the tack-specific kind
// (issue, project, ...) when Type is "node".
type Entity struct {
	Type       string    `json:"type"`
	NodeType   string    `json:"node_type,omitempty"`
	ID         uuid.UUID `json:"id"`
	Identifier string    `json:"identifier,omitempty"`
	Name       string    `json:"name,omitempty"`
}

// EventContext records scope and provenance. OrgID is mandatory for sharding,
// row-level security, and chain isolation.
type EventContext struct {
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

	// APITokenID identifies the token that authenticated the request on the
	// accepting auth event. The audit-consumer updates the token's last use
	// from that event instead of the app updating it during the request
	// (TACK-502). omitzero omits zero UUID arrays; omitempty does not. Preserve
	// omission to avoid changing context bytes in row hashes (TACK-514).
	APITokenID uuid.UUID `json:"api_token_id,omitzero" exhaustruct:"optional"`

	// CommitVersion is the FoundationDB outbox entry's versionstamp encoded as
	// 24 lowercase hexadecimal characters. Sorting these strings gives the
	// outbox commit order. The relay sets this field only when it is empty.
	// JSON encoding omits an empty value, preserving the context bytes used to
	// hash events that do not include this field.
	CommitVersion string `json:"commit_version,omitzero" exhaustruct:"optional"`

	// Format 2 events set these fields. JSON encoding omits each zero value.
	// Format 0 events keep the same context bytes that their row hashes cover.
	AuditFormatVersion uint16         `json:"audit_format_version,omitzero" exhaustruct:"optional"`
	OperationClass     OperationClass `json:"operation_class,omitzero" exhaustruct:"optional"`
	Phase              Phase          `json:"phase,omitzero" exhaustruct:"optional"`
	OperationID        uuid.UUID      `json:"operation_id,omitzero" exhaustruct:"optional"`
	ParentOperationID  uuid.UUID      `json:"parent_operation_id,omitzero" exhaustruct:"optional"`
	StartedAt          time.Time      `json:"started_at,omitzero" exhaustruct:"optional"`
	CompletedAt        time.Time      `json:"completed_at,omitzero" exhaustruct:"optional"`
	Target             *Target        `json:"target,omitempty" exhaustruct:"optional"`
	Read               *ReadEvidence  `json:"read,omitempty" exhaustruct:"optional"`
	CommittedSteps     []string       `json:"committed_steps,omitempty" exhaustruct:"optional"`
	// Selection records normalized read arguments. HTTPMethod and RequestPath
	// record the checked HTTP method and request path. JSON encoding omits empty
	// values to preserve earlier rows' context hashes.
	Selection   *ReadSelection `json:"selection,omitempty" exhaustruct:"optional"`
	HTTPMethod  string         `json:"http_method,omitempty" exhaustruct:"optional"`
	RequestPath string         `json:"request_path,omitempty" exhaustruct:"optional"`
}

type Source string

const (
	SourceMCP       Source = "mcp"
	SourceRPC       Source = "rpc"
	SourceSystem    Source = "system"
	SourceMigration Source = "migration"
	SourceSeed      Source = "seed"
	// SourceOperator marks a product row written through the operator
	// surface on a user's behalf (TACK-424).
	SourceOperator Source = "operator"
)

// Delta captures before/after for state-change verbs. Read verbs leave it nil.
type Delta struct {
	Before  json.RawMessage `json:"before,omitempty"`
	After   json.RawMessage `json:"after,omitempty"`
	Changed []string        `json:"changed,omitempty"`
	// Revision events store these digests in place of record values.
	BeforeSHA256 string `json:"before_sha256,omitempty"` //exhaustruct:optional
	AfterSHA256  string `json:"after_sha256,omitempty"`  //exhaustruct:optional
}

type Outcome string

const (
	OutcomeOK    Outcome = "ok"
	OutcomeError Outcome = "error"
	// OutcomeAttempted records access before execution.
	OutcomeAttempted Outcome = "attempted"
	// OutcomePending marks intent rows before the writer records an outcome.
	OutcomePending Outcome = "pending"
	// OutcomeUnrecorded marks rows from before the ledger stored outcomes.
	// Readers return it, but writers never store it. It does not imply success.
	OutcomeUnrecorded Outcome = "unrecorded"

	// OutcomeCompleted is a format 2 terminal outcome when an operation
	// finished. For a read, the read prepared its result.
	OutcomeCompleted Outcome = "completed"
	// OutcomeRefused is a format 2 terminal outcome when Tack rejected a request
	// before the operation ran. Authentication or authorization failure can
	// cause this rejection.
	OutcomeRefused Outcome = "refused"
	// OutcomeFailed is a format 2 terminal outcome when an operation stopped
	// and did not commit any effects.
	OutcomeFailed Outcome = "failed"
	// OutcomePartiallyCompleted is a format 2 terminal outcome when an operation
	// stopped after some of its steps committed.
	OutcomePartiallyCompleted Outcome = "partially_completed"
	// OutcomeIncomplete is a format 2 terminal outcome when the available
	// evidence cannot establish whether the operation finished.
	OutcomeIncomplete Outcome = "incomplete"
)

type EventError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
