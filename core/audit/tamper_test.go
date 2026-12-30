package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestVerifyBundleReportsEditedRow(t *testing.T) {
	dir := t.TempDir()
	orgID := uuid.Must(uuid.NewV7())
	row := Row{
		OrgID:      orgID,
		EventTime:  time.Now().UTC(),
		EventID:    uuid.Must(uuid.NewV7()),
		Seq:        1,
		Shard:      1,
		ActorID:    uuid.Must(uuid.NewV7()),
		ActorKind:  1,
		Action:     "node.read",
		Outcome:    OutcomeOK,
		EntityKind: "node",
		EntityID:   uuid.Must(uuid.NewV7()),
		Context: EventContext{
			OrgID:     orgID,
			RequestID: "req-tamper",
			Source:    SourceMCP,
		},
		HashVersion: AuditHashVersion3,
	}
	row.RowHash = hashExportTestRow(t, row)
	pub := writeSignedExportTestBundle(t, dir, []Row{row})

	jsonlPath := filepath.Join(dir, "events.jsonl")
	jsonlBytes, err := os.ReadFile(jsonlPath)
	if err != nil {
		t.Fatal(err)
	}

	var edited Row
	if err := json.Unmarshal(jsonlBytes, &edited); err != nil {
		t.Fatal(err)
	}

	edited.Action = "node.delete"
	editedBytes, err := json.Marshal(edited)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(jsonlPath, append(editedBytes, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}

	report, err := VerifyBundle(dir, pub)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	if report.HashMatches != 0 {
		t.Fatalf("hash matches = %d, want 0", report.HashMatches)
	}

	if len(report.ChainBreaks) == 0 ||
		!strings.Contains(report.ChainBreaks[0], row.EventID.String()) {
		t.Fatalf("chain breaks = %v, want row %s", report.ChainBreaks, row.EventID)
	}
}

// hashExportTestRow hashes typed event fields with the production writer's encoder.
func hashExportTestRow(t *testing.T, row Row) []byte {
	t.Helper()
	contextJSON, err := json.Marshal(row.Context)
	if err != nil {
		t.Fatal(err)
	}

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
