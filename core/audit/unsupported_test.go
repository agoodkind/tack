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

// TestVerifyBundleRejectsVersionOnlyRelabel changes only the declared hash
// version. Version 3 must hash its version number to reject this downgrade.
func TestVerifyBundleRejectsVersionOnlyRelabel(t *testing.T) {
	dir := t.TempDir()
	orgID := uuid.Must(uuid.NewV7())
	row := Row{
		OrgID:       orgID,
		EventTime:   time.Now().UTC().Truncate(time.Microsecond),
		EventID:     uuid.Must(uuid.NewV7()),
		Seq:         1,
		Shard:       1,
		ActorID:     uuid.Must(uuid.NewV7()),
		ActorKind:   5,
		Action:      "ops.test.relabel_only",
		Outcome:     OutcomeOK,
		EntityKind:  "system",
		EntityID:    orgID,
		Context:     EventContext{OrgID: orgID, Source: SourceSystem},
		HashVersion: AuditHashVersion3,
	}
	row.RowHash = hashExportTestRow(t, row)

	forged := row
	forged.HashVersion = auditHashVersion2
	pub := writeSignedExportTestBundle(t, dir, []Row{forged})

	report, err := VerifyBundle(dir, pub)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	if report.HashMatches != 0 {
		t.Fatalf("hash matches = %d, want 0; the relabeled row was accepted", report.HashMatches)
	}

	if report.Err() == nil {
		t.Fatal("relabeled row accepted, want a rejection")
	}
}

// TestVerifyBundleRejectsUnknownHashVersion checks a broken-row report rather
// than accepting an unwritten version as version 1 or aborting the verifier.
func TestVerifyBundleRejectsUnknownHashVersion(t *testing.T) {
	dir := t.TempDir()
	orgID := uuid.Must(uuid.NewV7())
	row := Row{
		OrgID:       orgID,
		EventTime:   time.Now().UTC().Truncate(time.Microsecond),
		EventID:     uuid.Must(uuid.NewV7()),
		Seq:         1,
		Shard:       1,
		ActorID:     uuid.Must(uuid.NewV7()),
		ActorKind:   5,
		Action:      "ops.test.unknown_version",
		Outcome:     OutcomeOK,
		EntityKind:  "system",
		EntityID:    orgID,
		Context:     EventContext{OrgID: orgID, Source: SourceSystem},
		HashVersion: auditHashVersion1,
	}
	row.RowHash = hashExportTestRow(t, row)
	forged := row
	forged.HashVersion = 0
	pub := writeSignedExportTestBundle(t, dir, []Row{forged})

	report, err := VerifyBundle(dir, pub)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	if report.HashMatches != 0 {
		t.Fatalf(
			"hash matches = %d, want 0; version 0 was accepted as version 1",
			report.HashMatches,
		)
	}

	if len(report.ChainBreaks) != 1 || !strings.Contains(report.ChainBreaks[0], "never wrote") {
		t.Fatalf("breaks = %v, want the unknown version named", report.ChainBreaks)
	}
}

// TestVerifyBundleRejectsPlantedPayloadKey requires strict typed decoding.
// An undeclared context key must fail with its key and line in the error
// instead of disappearing before hash reconstruction.
func TestVerifyBundleRejectsPlantedPayloadKey(t *testing.T) {
	dir := t.TempDir()
	orgID := uuid.Must(uuid.NewV7())
	row := Row{
		OrgID:       orgID,
		EventTime:   time.Now().UTC().Truncate(time.Microsecond),
		EventID:     uuid.Must(uuid.NewV7()),
		Seq:         1,
		Shard:       1,
		ActorID:     uuid.Must(uuid.NewV7()),
		ActorKind:   5,
		Action:      "ops.test.planted",
		Outcome:     OutcomeOK,
		EntityKind:  "system",
		EntityID:    orgID,
		Context:     EventContext{OrgID: orgID, Source: SourceSystem},
		HashVersion: AuditHashVersion3,
	}
	row.RowHash = hashExportTestRow(t, row)
	pub := writeSignedExportTestBundle(t, dir, []Row{row})

	jsonlPath := filepath.Join(dir, "events.jsonl")
	jsonlBytes, err := os.ReadFile(jsonlPath)
	if err != nil {
		t.Fatal(err)
	}

	var planted map[string]json.RawMessage
	if err := json.Unmarshal(jsonlBytes, &planted); err != nil {
		t.Fatal(err)
	}

	var plantedContext map[string]json.RawMessage
	if err := json.Unmarshal(planted["Context"], &plantedContext); err != nil {
		t.Fatal(err)
	}

	plantedContext["approved_by"] = json.RawMessage(`"alice"`)
	contextBytes, err := json.Marshal(plantedContext)
	if err != nil {
		t.Fatal(err)
	}

	planted["Context"] = contextBytes
	plantedBytes, err := json.Marshal(planted)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(jsonlPath, append(plantedBytes, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}

	report, err := VerifyBundle(dir, pub)
	if err == nil {
		t.Fatalf("planted context key accepted; report = %+v", report)
	}

	if !strings.Contains(err.Error(), "approved_by") || !strings.Contains(err.Error(), "line 1") {
		t.Fatalf("verify error = %v, want the planted key and the bundle line named", err)
	}
}
