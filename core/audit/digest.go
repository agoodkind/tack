package audit

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// RowHashInput contains the fields used to construct one chain hash payload.
type RowHashInput struct {
	Event       Event
	EventID     uuid.UUID
	Shard       int16
	Seq         int64
	PIIRef      uuid.UUID
	ContextJSON []byte
	DeltaJSON   []byte
	LastHash    []byte
	Version     int16
}

// HashRowForEvent computes a ledger hash from the previous hash and event.
//
// The hash version controls which fields and timestamp precision the
// calculation uses.
//
// Example:
//
//	RowHashInput{Version: 3, Seq: 1}
func HashRowForEvent(in RowHashInput) ([]byte, error) {
	// Version 3 hashes the microsecond precision stored by TIMESTAMPTZ.
	// Versions 1 and 2 hashed producer nanoseconds that the database did not
	// store. Verification tries every lost remainder for those rows (TACK-445).
	eventTime := in.Event.OccurredAt.UTC().Format(time.RFC3339Nano)
	if in.Version == AuditHashVersion3 {
		eventTime = in.Event.OccurredAt.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)
	}

	payload := rowHashPayloadV1{
		OrgID:       in.Event.Context.OrgID,
		Shard:       in.Shard,
		Seq:         in.Seq,
		EventID:     in.EventID,
		EventTime:   eventTime,
		ActorID:     in.Event.Actor.ID,
		ActorKind:   in.Event.Actor.Type,
		Action:      in.Event.Verb,
		EntityKind:  in.Event.Entity.Type,
		EntityID:    in.Event.Entity.ID,
		PIIRef:      in.PIIRef,
		Context:     json.RawMessage(in.ContextJSON),
		Delta:       json.RawMessage(in.DeltaJSON),
		Idempotency: in.Event.IdempotencyKey,
	}
	payloadV2 := rowHashPayloadV2{
		rowHashPayloadV1: payload,
		Outcome:          in.Event.Outcome,
		Error:            in.Event.Error,
		Extra:            in.Event.Extra,
	}
	switch in.Version {
	case auditHashVersion1:
		return hashRow(in.LastHash, payload)
	case auditHashVersion2:
		return hashRow(in.LastHash, payloadV2)
	case AuditHashVersion3:
		// Hash the version to prevent relabeling a version 3 row as version 2.
		// Their other fields and whole-microsecond timestamps can match.
		return hashRow(
			in.LastHash,
			rowHashPayloadV3{rowHashPayloadV2: payloadV2, HashVersion: in.Version},
		)
	default:
		return nil, fmt.Errorf("unsupported audit hash version %d", in.Version)
	}
}

const (
	auditHashVersion1 int16 = 1
	auditHashVersion2 int16 = 2
	// AuditHashVersion3 includes the version in the hash payload.
	AuditHashVersion3 int16 = 3
	// AuditHashVersionCurrent sets both the hash payload version and the stored
	// hash_version column in appendChainRow.
	AuditHashVersionCurrent = AuditHashVersion3
)

type rowHashPayloadV1 struct {
	OrgID       uuid.UUID       `json:"org_id"`
	Shard       int16           `json:"shard"`
	Seq         int64           `json:"seq"`
	EventID     uuid.UUID       `json:"event_id"`
	EventTime   string          `json:"event_time"`
	ActorID     uuid.UUID       `json:"actor_id"`
	ActorKind   ActorType       `json:"actor_kind"`
	Action      string          `json:"action"`
	EntityKind  string          `json:"entity_kind"`
	EntityID    uuid.UUID       `json:"entity_id"`
	PIIRef      uuid.UUID       `json:"pii_ref"`
	Context     json.RawMessage `json:"context"`
	Delta       json.RawMessage `json:"delta"`
	Idempotency string          `json:"idempotency"`
}

type rowHashPayloadV2 struct {
	rowHashPayloadV1
	Outcome Outcome         `json:"outcome"`
	Error   *EventError     `json:"error"`
	Extra   json.RawMessage `json:"extra"`
}

type rowHashPayloadV3 struct {
	rowHashPayloadV2
	HashVersion int16 `json:"hash_version"`
}
