// export_stream_order_test.go checks equal chain verdicts across ledger row orders.

package audit

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestExportRowOrderDoesNotChangeTheChainVerdict compares ordered rows with
// interleaved, reversed, and rotated shard sequences. Whole-range exports do
// not request ORDER BY; the verifier must sort per-shard links before checking.
func TestExportRowOrderDoesNotChangeTheChainVerdict(t *testing.T) {
	const shards, perShard = 6, 100
	orgID := uuid.Must(uuid.NewV7())
	chained := chainedLedgerRows(t, orgID, shards, perShard)
	scrambledRows := scrambleRowOrder(chained)
	// Verify fixture ordering before exporting to exclude an ineffective scramble.
	assertShardsInterleaved(t, scrambledRows)

	inFileOrder := exportedVerifyReport(t, orgID, chained)
	scrambled := exportedVerifyReport(t, orgID, scrambledRows)

	for name, report := range map[string]*VerifyReport{
		"chain order": inFileOrder,
		"scrambled":   scrambled,
	} {
		if report.RowsScanned != shards*perShard {
			t.Fatalf("%s: rows scanned = %d, want %d", name, report.RowsScanned, shards*perShard)
		}

		if report.HashMatches != shards*perShard {
			t.Fatalf("%s: hash matches = %d, want %d", name, report.HashMatches, shards*perShard)
		}

		if len(report.ChainBreaks) != 0 {
			t.Fatalf("%s: chain breaks = %v, want none", name, report.ChainBreaks)
		}

		if report.ChainGapCount != 0 {
			t.Fatalf(
				"%s: sequence gaps = %d, want 0; the row order must not invent a gap",
				name,
				report.ChainGapCount,
			)
		}

		if verdict := report.Err(); verdict != nil {
			t.Fatalf("%s: %v", name, verdict)
		}
	}
}

// chainedLedgerRows builds perShard correctly linked rows for each shard.
func chainedLedgerRows(t *testing.T, orgID uuid.UUID, shards, perShard int) []Row {
	t.Helper()
	base := time.Now().UTC().Add(-time.Hour)

	rows := make([]Row, 0, shards*perShard)
	for shard := range shards {
		var prevHash []byte

		for seq := 1; seq <= perShard; seq++ {
			row := Row{
				OrgID: orgID,
				EventTime: base.Add(
					time.Duration(shard*perShard+seq) * time.Millisecond,
				).Truncate(
					time.Microsecond,
				),
				EventID:     uuid.Must(uuid.NewV7()),
				Seq:         int64(seq),
				Shard:       int16(shard),
				ActorID:     uuid.Must(uuid.NewV7()),
				ActorKind:   5,
				Action:      "ops.test.export_order",
				Outcome:     OutcomeOK,
				EntityKind:  "system",
				EntityID:    orgID,
				Context:     EventContext{OrgID: orgID, Source: SourceSystem},
				PrevHash:    prevHash,
				HashVersion: AuditHashVersion3,
			}
			row.RowHash = hashExportTestRow(t, row)
			prevHash = row.RowHash
			rows = append(rows, row)
		}
	}

	return rows
}
