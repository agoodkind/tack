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

// TestVerifyReportErrRejectsTamperedBundle checks nil for a clean bundle and
// a hash-failure verdict after editing a row, independently of report display.
func TestVerifyReportErrRejectsTamperedBundle(t *testing.T) {
	dir := t.TempDir()
	orgID := uuid.Must(uuid.NewV7())
	row := Row{
		OrgID:       orgID,
		EventTime:   time.Now().UTC(),
		EventID:     uuid.Must(uuid.NewV7()),
		Seq:         1,
		Shard:       1,
		ActorID:     uuid.Must(uuid.NewV7()),
		ActorKind:   5,
		Action:      "ops.test.verdict",
		Outcome:     OutcomeOK,
		EntityKind:  "system",
		EntityID:    orgID,
		Context:     EventContext{OrgID: orgID, Source: SourceSystem},
		HashVersion: AuditHashVersion3,
	}
	row.RowHash = hashExportTestRow(t, row)
	pub := writeSignedExportTestBundle(t, dir, []Row{row})

	clean, err := VerifyBundle(dir, pub)
	if err != nil {
		t.Fatalf("verify clean bundle: %v", err)
	}

	if verdict := clean.Err(); verdict != nil {
		t.Fatalf("clean bundle rejected: %v", verdict)
	}

	jsonlPath := filepath.Join(dir, "events.jsonl")
	jsonlBytes, err := os.ReadFile(jsonlPath)
	if err != nil {
		t.Fatal(err)
	}

	var edited Row
	if err := json.Unmarshal(jsonlBytes, &edited); err != nil {
		t.Fatal(err)
	}

	edited.Action = "ops.test.tampered"
	editedBytes, err := json.Marshal(edited)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(jsonlPath, append(editedBytes, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}

	tampered, err := VerifyBundle(dir, pub)
	if err != nil {
		t.Fatalf("verify tampered bundle: %v", err)
	}

	verdict := tampered.Err()
	if verdict == nil {
		t.Fatal("tampered bundle accepted, want a rejection")
	}

	if !strings.Contains(verdict.Error(), "hash") {
		t.Fatalf("verdict = %v, want it to name the hash failure", verdict)
	}
}

// TestVerifyBundleReportsOnlyEditedRowFailure checks one broken row without
// rejecting valid successors or inventing sequence gaps after the mismatch.
func TestVerifyBundleReportsOnlyEditedRowFailure(t *testing.T) {
	dir := t.TempDir()
	orgID := uuid.Must(uuid.NewV7())
	rows := make([]Row, 0, 4)
	var prevHash []byte

	for seq := int64(1); seq <= 4; seq++ {
		row := Row{
			OrgID:      orgID,
			EventTime:  time.Now().UTC(),
			EventID:    uuid.Must(uuid.NewV7()),
			Seq:        seq,
			Shard:      1,
			ActorID:    uuid.Must(uuid.NewV7()),
			ActorKind:  5,
			Action:     "ops.test.chain",
			Outcome:    OutcomeOK,
			EntityKind: "system",
			EntityID:   orgID,
			Context: EventContext{
				OrgID:  orgID,
				Source: SourceSystem,
			},
			HashVersion: AuditHashVersion3,
			PrevHash:    prevHash,
		}
		row.RowHash = hashExportTestRow(t, row)
		prevHash = row.RowHash
		rows = append(rows, row)
	}

	pub := writeSignedExportTestBundle(t, dir, rows)

	jsonlPath := filepath.Join(dir, "events.jsonl")
	original, err := os.ReadFile(jsonlPath)
	if err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(strings.TrimRight(string(original), "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("bundle lines = %d, want 4", len(lines))
	}

	var edited Row
	if err := json.Unmarshal([]byte(lines[1]), &edited); err != nil {
		t.Fatal(err)
	}

	edited.Action = "ops.test.tampered"
	editedLine, err := json.Marshal(edited)
	if err != nil {
		t.Fatal(err)
	}

	lines[1] = string(editedLine)
	if err := os.WriteFile(jsonlPath, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	report, err := VerifyBundle(dir, pub)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	if report.HashMatches != 3 {
		t.Fatalf("hash matches = %d, want 3 of 4 rows still intact", report.HashMatches)
	}

	if len(report.ChainBreaks) != 1 {
		t.Fatalf("chain breaks = %v, want exactly the one edited row", report.ChainBreaks)
	}

	if !strings.Contains(report.ChainBreaks[0], edited.EventID.String()) {
		t.Fatalf(
			"break = %q, want it to name the edited row %s",
			report.ChainBreaks[0],
			edited.EventID,
		)
	}

	// Every row's sequence must update tracking even when its hash fails.
	if report.ChainGapCount != 0 {
		t.Fatalf("sequence gaps = %d in a contiguous bundle, want 0", report.ChainGapCount)
	}

	if report.Err() == nil {
		t.Fatal("tampered bundle accepted")
	}
}

// WithNodeHistoryRowLimit lowers the row cap for external truncation tests.
func WithNodeHistoryRowLimit(filter NodeHistoryFilter, limit int) NodeHistoryFilter {
	filter.rowLimitOverride = limit

	return filter
}
