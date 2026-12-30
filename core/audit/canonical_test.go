package audit

import (
	"bytes"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestHashRowChainsPreviousHash(t *testing.T) {
	prev := []byte("seed")
	h1, err := hashEncodedRow(prev, []byte("{\"k\":1}"))
	if err != nil {
		t.Fatal(err)
	}

	h2, err := hashEncodedRow(prev, []byte("{\"k\":1}"))
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(h1, h2) {
		t.Errorf("hashRow not deterministic")
	}

	h3, err := hashEncodedRow(append(prev, 'x'), []byte("{\"k\":1}"))
	if err != nil {
		t.Fatal(err)
	}

	if bytes.Equal(h1, h3) {
		t.Errorf("hashRow ignored prevHash")
	}
}

// TestShardOfPinnedAndBucketed checks a stored shard assignment and the valid
// shard range. Changes require the forward-only procedure in
// docs/runbooks/audit/shards.md.
func TestShardOfPinnedAndBucketed(t *testing.T) {
	a := uuid.MustParse("019dd220-440e-729a-a442-281aaf73ca30")
	e := uuid.MustParse("019dd221-440e-729a-a442-281aaf73ca30")
	if got := ShardOf(a, e); got != 46 {
		t.Fatalf("ShardOf(pinned pair) = %d, want 46", got)
	}

	if ShardCount != 256 {
		t.Fatalf(
			"ShardCount = %d, want 256; a change here is a rebucket, see the runbook",
			ShardCount,
		)
	}

	for i := range 4096 {
		actor := uuid.New()
		event := uuid.New()
		got := ShardOf(actor, event)
		if got < 0 || got >= ShardCount {
			t.Fatalf("sample %d: ShardOf out of [0, %d): %d", i, ShardCount, got)
		}

		if ShardOf(actor, event) != got {
			t.Fatalf("sample %d: ShardOf not stable", i)
		}
	}
}

// TestHashRowVersion3HashesStoredPrecision checks equal version 3 hashes for
// nanosecond input and its stored microsecond timestamp. Version 2 must differ
// on that pair and requires lost-remainder recovery (TACK-445).
func TestHashRowVersion3HashesStoredPrecision(t *testing.T) {
	base := RowHashInput{
		Event: Event{
			EventID: uuid.MustParse("019dd226-440e-729a-a442-281aaf73ca30"),
			Actor: Actor{
				Type: ActorOperator,
				ID:   uuid.MustParse("019dd227-440e-729a-a442-281aaf73ca30"),
			},
			Entity: Entity{
				Type: "system",
				ID:   uuid.MustParse("019dd228-440e-729a-a442-281aaf73ca30"),
			},
			Context:    EventContext{OrgID: uuid.MustParse("019dd229-440e-729a-a442-281aaf73ca30")},
			Verb:       "ops.test",
			Outcome:    OutcomeOK,
			OccurredAt: time.Date(2026, 8, 10, 4, 17, 1, 59766789, time.UTC),
		},
		EventID:     uuid.MustParse("019dd226-440e-729a-a442-281aaf73ca30"),
		Shard:       9,
		Seq:         1,
		PIIRef:      uuid.Nil,
		ContextJSON: []byte("{}"),
		DeltaJSON:   []byte("null"),
		Version:     AuditHashVersion3,
	}
	nanoHash, err := HashRowForEvent(base)
	if err != nil {
		t.Fatal(err)
	}

	stored := base
	stored.Event.OccurredAt = base.Event.OccurredAt.Truncate(time.Microsecond)
	storedHash, err := HashRowForEvent(stored)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(nanoHash, storedHash) {
		t.Fatal(
			"version 3 hash differs between nanosecond and stored-precision timestamps; verification cannot recompute it",
		)
	}

	nanoV2 := base
	nanoV2.Version = auditHashVersion2
	storedV2 := stored
	storedV2.Version = auditHashVersion2
	nanoV2Hash, err := HashRowForEvent(nanoV2)
	if err != nil {
		t.Fatal(err)
	}

	storedV2Hash, err := HashRowForEvent(storedV2)
	if err != nil {
		t.Fatal(err)
	}

	if bytes.Equal(nanoV2Hash, storedV2Hash) {
		t.Fatal(
			"version 2 hash unexpectedly precision-insensitive; the legacy candidate search would be unnecessary",
		)
	}
}
