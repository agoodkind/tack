package audit

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestHashRowVersion1MatchesStoredDigest(t *testing.T) {
	input := RowHashInput{
		Event: Event{
			EventID: uuid.MustParse("019dd222-440e-729a-a442-281aaf73ca30"),
			Actor: Actor{
				Type: ActorUser,
				ID:   uuid.MustParse("019dd223-440e-729a-a442-281aaf73ca30"),
			},
			Entity: Entity{
				Type: "node",
				ID:   uuid.MustParse("019dd224-440e-729a-a442-281aaf73ca30"),
			},
			Context: EventContext{
				OrgID: uuid.MustParse("019dd225-440e-729a-a442-281aaf73ca30"),
			},
			Verb:           "node.read",
			OccurredAt:     time.Date(2026, 8, 8, 12, 0, 0, 123456789, time.UTC),
			IdempotencyKey: "idem-1",
		},
		EventID:     uuid.MustParse("019dd222-440e-729a-a442-281aaf73ca30"),
		Shard:       7,
		Seq:         3,
		PIIRef:      uuid.Nil,
		ContextJSON: []byte(`{"org_id":"019dd225-440e-729a-a442-281aaf73ca30"}`),
		DeltaJSON:   []byte("null"),
		LastHash:    []byte("previous"),
		Version:     auditHashVersion1,
	}
	got, err := HashRowForEvent(input)
	if err != nil {
		t.Fatal(err)
	}

	const want = "3ffd5f063b1ae28d9e1d7c6653958529ff622904fc3c03875fb810869d614708"
	if hex.EncodeToString(got) != want {
		t.Fatalf("version 1 digest = %s, want %s", hex.EncodeToString(got), want)
	}
}

func TestHashRowVersion2CoversOutcome(t *testing.T) {
	input := RowHashInput{
		Event: Event{
			EventID: uuid.MustParse("019dd226-440e-729a-a442-281aaf73ca30"),
			Actor: Actor{
				Type: ActorUser,
				ID:   uuid.MustParse("019dd227-440e-729a-a442-281aaf73ca30"),
			},
			Entity: Entity{
				Type: "node",
				ID:   uuid.MustParse("019dd228-440e-729a-a442-281aaf73ca30"),
			},
			Context:    EventContext{OrgID: uuid.MustParse("019dd229-440e-729a-a442-281aaf73ca30")},
			Verb:       "node.update",
			Outcome:    OutcomeOK,
			OccurredAt: time.Date(2026, 8, 8, 12, 0, 0, 0, time.UTC),
		},
		EventID:     uuid.MustParse("019dd226-440e-729a-a442-281aaf73ca30"),
		Shard:       9,
		Seq:         1,
		PIIRef:      uuid.Nil,
		ContextJSON: []byte("{}"),
		DeltaJSON:   []byte("null"),
		Version:     auditHashVersion2,
	}
	okHash, err := HashRowForEvent(input)
	if err != nil {
		t.Fatal(err)
	}

	input.Event.Outcome = OutcomeError
	errorHash, err := HashRowForEvent(input)
	if err != nil {
		t.Fatal(err)
	}

	if bytes.Equal(okHash, errorHash) {
		t.Fatal("version 2 hash ignored outcome")
	}
}

// TestHashRowVersion1MatchesLegacyMapPayload proves the version 1 digest did
// not change when the payload moved from a map to a struct. The map below is
// the exact payload the writer built before that refactor, field for field.
// Without this, the stored-digest test only pins the new code against itself
// and every historical row could silently stop verifying.
func TestHashRowVersion1MatchesLegacyMapPayload(t *testing.T) {
	occurred := time.Date(2026, 8, 8, 12, 0, 0, 123456789, time.UTC)
	orgID := uuid.MustParse("019dd225-440e-729a-a442-281aaf73ca30")
	eventID := uuid.MustParse("019dd222-440e-729a-a442-281aaf73ca30")
	actorID := uuid.MustParse("019dd223-440e-729a-a442-281aaf73ca30")
	entityID := uuid.MustParse("019dd224-440e-729a-a442-281aaf73ca30")
	contextJSON := []byte(`{"org_id":"019dd225-440e-729a-a442-281aaf73ca30"}`)
	deltaJSON := []byte("null")
	lastHash := []byte("previous")

	legacy := map[string]any{
		"org_id":      orgID,
		"shard":       int16(7),
		"seq":         int64(3),
		"event_id":    eventID,
		"event_time":  occurred.UTC().Format(time.RFC3339Nano),
		"actor_id":    actorID,
		"actor_kind":  ActorUser,
		"action":      "node.read",
		"entity_kind": "node",
		"entity_id":   entityID,
		"pii_ref":     uuid.Nil,
		"context":     json.RawMessage(contextJSON),
		"delta":       json.RawMessage(deltaJSON),
		"idempotency": "idem-1",
	}
	encoded, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}

	want, err := hashEncodedRow(lastHash, encoded)
	if err != nil {
		t.Fatalf("legacy hash: %v", err)
	}

	got, err := HashRowForEvent(RowHashInput{
		Event: Event{
			EventID:        eventID,
			Actor:          Actor{Type: ActorUser, ID: actorID},
			Entity:         Entity{Type: "node", ID: entityID},
			Context:        EventContext{OrgID: orgID},
			Verb:           "node.read",
			OccurredAt:     occurred,
			IdempotencyKey: "idem-1",
		},
		EventID:     eventID,
		Shard:       7,
		Seq:         3,
		PIIRef:      uuid.Nil,
		ContextJSON: contextJSON,
		DeltaJSON:   deltaJSON,
		LastHash:    lastHash,
		Version:     auditHashVersion1,
	})
	if err != nil {
		t.Fatalf("version 1 hash: %v", err)
	}

	if hex.EncodeToString(got) != hex.EncodeToString(want) {
		t.Fatalf(
			"version 1 digest changed: got %s, legacy %s",
			hex.EncodeToString(got),
			hex.EncodeToString(want),
		)
	}
}
