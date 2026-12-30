package audit

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestVerifyBundleRecoversLegacyRows hashes a nanosecond version 2 timestamp
// before replacing it with stored microsecond precision. Verification must
// recover the original hash through the lost-remainder search (TACK-445).
func TestVerifyBundleRecoversLegacyRows(t *testing.T) {
	dir := t.TempDir()
	orgID := uuid.Must(uuid.NewV7())
	originalTime := time.Date(2026, 8, 10, 4, 17, 1, 59766789, time.UTC)
	row := Row{
		OrgID:       orgID,
		EventTime:   originalTime,
		EventID:     uuid.Must(uuid.NewV7()),
		Seq:         1,
		Shard:       1,
		ActorID:     uuid.Must(uuid.NewV7()),
		ActorKind:   5,
		Action:      "ops.test.legacy",
		Outcome:     OutcomeOK,
		EntityKind:  "system",
		EntityID:    orgID,
		Context:     EventContext{OrgID: orgID, Source: SourceSystem},
		HashVersion: auditHashVersion2,
	}
	row.RowHash = hashExportTestRow(t, row)
	row.EventTime = originalTime.Truncate(time.Microsecond)
	pub := writeSignedExportTestBundle(t, dir, []Row{row})

	report, err := VerifyBundle(dir, pub)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	if report.HashMatches != 1 {
		t.Fatalf(
			"hash matches = %d, want 1; the candidate search must recover the legacy row",
			report.HashMatches,
		)
	}

	if verdict := report.Err(); verdict != nil {
		t.Fatalf("honest legacy bundle rejected: %v", verdict)
	}
}

// TestVerifyBundleRejectsHashVersionDowngrade changes row content and claims
// version 2 without updating hashes. Legacy recovery must not accept the edit.
func TestVerifyBundleRejectsHashVersionDowngrade(t *testing.T) {
	dir := t.TempDir()
	orgID := uuid.Must(uuid.NewV7())
	rows := make([]Row, 0, 2)
	var prevHash []byte

	for seq := int64(1); seq <= 2; seq++ {
		row := Row{
			OrgID:      orgID,
			EventTime:  time.Now().UTC(),
			EventID:    uuid.Must(uuid.NewV7()),
			Seq:        seq,
			Shard:      1,
			ActorID:    uuid.Must(uuid.NewV7()),
			ActorKind:  5,
			Action:     "ops.test.downgrade",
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

	rows[1].Action = "ops.test.forged"
	rows[1].HashVersion = auditHashVersion2
	pub := writeSignedExportTestBundle(t, dir, rows)

	report, err := VerifyBundle(dir, pub)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	verdict := report.Err()
	if verdict == nil {
		t.Fatal("downgraded tampered row accepted, want a rejection")
	}

	if !strings.Contains(verdict.Error(), "hash") {
		t.Fatalf("verdict = %v, want it to name the hash failure", verdict)
	}

	if len(report.ChainBreaks) == 0 ||
		!strings.Contains(report.ChainBreaks[0], rows[1].EventID.String()) {
		t.Fatalf(
			"chain breaks = %v, want the relabeled row %s named",
			report.ChainBreaks,
			rows[1].EventID,
		)
	}
}

// TestVerifyBundleRejectsRelabeledVersion3Timestamp subtracts one nanosecond
// and claims version 2. Stored timestamps cannot include that remainder;
// candidate recovery must not reconstruct and accept the original instant.
func TestVerifyBundleRejectsRelabeledVersion3Timestamp(t *testing.T) {
	dir := t.TempDir()
	orgID := uuid.Must(uuid.NewV7())
	stored := time.Now().UTC().Truncate(time.Microsecond)
	row := Row{
		OrgID:       orgID,
		EventTime:   stored,
		EventID:     uuid.Must(uuid.NewV7()),
		Seq:         1,
		Shard:       1,
		ActorID:     uuid.Must(uuid.NewV7()),
		ActorKind:   5,
		Action:      "ops.test.relabel",
		Outcome:     OutcomeOK,
		EntityKind:  "system",
		EntityID:    orgID,
		Context:     EventContext{OrgID: orgID, Source: SourceSystem},
		HashVersion: AuditHashVersion3,
	}
	row.RowHash = hashExportTestRow(t, row)

	forged := row
	forged.HashVersion = auditHashVersion2
	forged.EventTime = stored.Add(-time.Nanosecond)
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

	if len(report.ChainBreaks) == 0 || !strings.Contains(report.ChainBreaks[0], "sub-microsecond") {
		t.Fatalf("breaks = %v, want the sub-microsecond timestamp named", report.ChainBreaks)
	}
}
