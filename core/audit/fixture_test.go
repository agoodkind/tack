package audit

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func writeSignedExportTestBundle(t *testing.T, dir string, rows []Row) ed25519.PublicKey {
	t.Helper()

	return writeSignedExportTestBundleDeclaring(t, dir, rows, len(rows))
}

// writeSignedExportTestBundleDeclaring signs a supplied count independently of
// the actual row count to test truncated or incorrect export declarations.
func writeSignedExportTestBundleDeclaring(
	t *testing.T,
	dir string,
	rows []Row,
	declaredRowCount int,
) ed25519.PublicKey {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	jsonlPath := filepath.Join(dir, "events.jsonl")
	file, err := os.Create(jsonlPath)
	if err != nil {
		t.Fatal(err)
	}

	for _, row := range rows {
		if err := json.NewEncoder(file).Encode(row); err != nil {
			t.Fatal(err)
		}
	}

	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	jsonlBytes, err := os.ReadFile(jsonlPath)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	manifest := ExportManifest{
		ExportID:    uuid.Must(uuid.NewV7()),
		OrgID:       rows[0].OrgID,
		Oldest:      now.Add(-time.Hour),
		Latest:      now.Add(time.Hour),
		RowCount:    declaredRowCount,
		FileSHA256:  hex.EncodeToString(sumSHA256(jsonlBytes)),
		SignatureBy: "test",
	}
	signable, err := json.Marshal(
		struct {
			ExportID    uuid.UUID `json:"export_id"`
			OrgID       uuid.UUID `json:"org_id"`
			Oldest      time.Time `json:"oldest"`
			Latest      time.Time `json:"latest"`
			RowCount    int       `json:"row_count"`
			FileSHA256  string    `json:"file_sha256"`
			SignatureBy string    `json:"signing_key_id"`
		}{
			manifest.ExportID,
			manifest.OrgID,
			manifest.Oldest,
			manifest.Latest,
			manifest.RowCount,
			manifest.FileSHA256,
			manifest.SignatureBy,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	manifest.Signature = hex.EncodeToString(ed25519.Sign(priv, signable))
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), manifestBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	return pub
}
