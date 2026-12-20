package integration_test

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"goodkind.io/tack/internal/audit"
)

// storedBundleRows is the number of rows in the stored export.
const storedBundleRows = 4

// TestRuntimeAuditStoredRowsWithoutOwner verifies the export that revision
// ee06d5ad wrote before Target declared OwnerID. Its rows are a format 0 read,
// a format 2 resource change with a protected reference, a relationship
// change, and a read with a manifest. Each row must pass offline verification
// and must encode to its stored bytes.
func TestRuntimeAuditStoredRowsWithoutOwner(t *testing.T) {
	directory := filepath.Join("testdata", "legacy_audit", "ee06d5ad_bundle")
	keyText, err := os.ReadFile(filepath.Join(directory, "signer_public_key.hex"))
	if err != nil {
		t.Fatalf("read the signer public key: %v", err)
	}

	public, err := hex.DecodeString(strings.TrimSpace(string(keyText)))
	if err != nil {
		t.Fatalf("decode the signer public key: %v", err)
	}

	report, err := audit.VerifyBundle(directory, ed25519.PublicKey(public))
	if err != nil {
		t.Fatalf("verify the stored bundle: %v", err)
	}

	if report.Err() != nil || report.RowsScanned != storedBundleRows ||
		report.HashMatches != storedBundleRows {
		t.Fatalf(
			"stored bundle report = %+v, err = %v, want %d verified rows",
			report,
			report.Err(),
			storedBundleRows,
		)
	}

	names, err := filepath.Glob(filepath.Join(directory, "events-*.jsonl"))
	if err != nil || len(names) != 1 {
		t.Fatalf("stored bundle rows files = %v, %v, want one file", names, err)
	}

	stored, err := os.ReadFile(names[0])
	if err != nil {
		t.Fatalf("read the stored rows: %v", err)
	}

	for line := range bytes.SplitSeq(bytes.TrimSuffix(stored, []byte("\n")), []byte("\n")) {
		var row audit.Row
		if err := json.Unmarshal(line, &row); err != nil {
			t.Fatalf("decode a stored row: %v", err)
		}

		encoded, err := json.Marshal(row)
		if err != nil {
			t.Fatalf("encode stored row %s: %v", row.EventID, err)
		}

		if !bytes.Equal(encoded, line) {
			t.Fatalf("stored row %s encodes to %s, want %s", row.EventID, encoded, line)
		}
	}
}
