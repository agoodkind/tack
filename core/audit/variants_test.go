package audit

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestVerifyBundleAcceptsEveryTokenIDEncodingTheLedgerWrote checks one chain
// with omitted IDs, historical explicit zero IDs, nonzero IDs, and current
// omission rules (TACK-514). Every historical encoding must verify.
func TestVerifyBundleAcceptsEveryTokenIDEncodingTheLedgerWrote(t *testing.T) {
	orgID := uuid.Must(uuid.NewV7())
	tokenID := uuid.Must(uuid.NewV7())
	rows := []Row{
		tokenIDTestRow(orgID, "node.read", auditHashVersion2, uuid.Nil),
		tokenIDTestRow(orgID, "node.update", AuditHashVersion3, uuid.Nil),
		tokenIDTestRow(orgID, "node.create", AuditHashVersion3, uuid.Nil),
		tokenIDTestRow(orgID, string(VerbAuthTokenUsed), AuditHashVersion3, tokenID),
		tokenIDTestRow(orgID, "node.delete", AuditHashVersion3, uuid.Nil),
	}
	currentContext := marshalTokenIDTestContext(t, rows[4].Context)
	if strings.Contains(string(currentContext), "api_token_id") {
		t.Fatalf("current context encoding %s includes an unexpected zero token ID", currentContext)
	}

	contexts := [][]byte{
		marshalTokenIDTestContext(t, contextBeforeTokenIDFrom(rows[0].Context)),
		marshalTokenIDTestContext(t, contextBeforeTokenIDFrom(rows[1].Context)),
		marshalTokenIDTestContext(
			t,
			contextWithOmitemptyTokenID{contextBeforeTokenIDFrom(rows[2].Context), uuid.Nil},
		),
		marshalTokenIDTestContext(
			t,
			contextWithOmitemptyTokenID{contextBeforeTokenIDFrom(rows[3].Context), tokenID},
		),
		currentContext,
	}
	if !strings.Contains(
		string(contexts[2]),
		`"api_token_id":"00000000-0000-0000-0000-000000000000"`,
	) {
		t.Fatalf(
			"legacy context encoding %s does not include the explicit zero token ID",
			contexts[2],
		)
	}

	rows = chainTokenIDTestRows(t, rows, contexts)
	dir := t.TempDir()
	pub := writeSignedExportTestBundle(t, dir, rows)

	report, err := VerifyBundle(dir, pub)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	if len(report.ChainBreaks) != 0 {
		t.Fatalf("chain breaks = %v, want none", report.ChainBreaks)
	}

	if report.HashMatches != len(rows) {
		t.Fatalf("hash matches = %d, want %d", report.HashMatches, len(rows))
	}
}

// TestVerifyBundleReportsEditedZeroTokenIDRows verifies that bundle checking
// rejects edits to rows with an explicit zero token ID. It changes one row's
// action and adds a forged token ID to another row's context.
func TestVerifyBundleReportsEditedZeroTokenIDRows(t *testing.T) {
	orgID := uuid.Must(uuid.NewV7())
	rows := []Row{
		tokenIDTestRow(orgID, "node.read", AuditHashVersion3, uuid.Nil),
		tokenIDTestRow(orgID, "node.update", AuditHashVersion3, uuid.Nil),
	}
	contexts := [][]byte{
		marshalTokenIDTestContext(
			t,
			contextWithOmitemptyTokenID{contextBeforeTokenIDFrom(rows[0].Context), uuid.Nil},
		),
		marshalTokenIDTestContext(
			t,
			contextWithOmitemptyTokenID{contextBeforeTokenIDFrom(rows[1].Context), uuid.Nil},
		),
	}
	rows = chainTokenIDTestRows(t, rows, contexts)
	rows[0].Action = "node.delete"
	rows[1].Context.APITokenID = uuid.Must(uuid.NewV7())
	dir := t.TempDir()
	pub := writeSignedExportTestBundle(t, dir, rows)

	report, err := VerifyBundle(dir, pub)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	if report.HashMatches != 0 {
		t.Fatalf("hash matches = %d, want 0", report.HashMatches)
	}

	breaks := strings.Join(report.ChainBreaks, "\n")

	for _, row := range rows {
		if !strings.Contains(breaks, row.EventID.String()+" hash mismatch") {
			t.Fatalf(
				"chain breaks = %v, want a hash mismatch for row %s",
				report.ChainBreaks,
				row.EventID,
			)
		}
	}
}
