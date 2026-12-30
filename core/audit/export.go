package audit

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
)

// RowSource visits matching ledger rows individually. Reader implements it
// in production; test sources generate large exports without retaining all
// rows.
type RowSource interface {
	StreamQuery(ctx context.Context, f QueryFilter, visit RowVisitor) error
}

// ExportManifest identifies one exported bundle. Its signature covers every
// field except Signature. The bundle consists of this manifest and its rows
// file.
type ExportManifest struct {
	ExportID uuid.UUID `json:"export_id"`
	OrgID    uuid.UUID `json:"org_id"`
	Oldest   time.Time `json:"oldest"`
	Latest   time.Time `json:"latest"`
	RowCount int       `json:"row_count"`
	// EventsFile specifies the signed rows file name, preventing substitution
	// of another export's file. Older manifests omit it and use a fixed name.
	EventsFile  string `json:"events_file,omitempty"`
	FileSHA256  string `json:"file_sha256"`
	SignatureBy string `json:"signing_key_id"`
	Signature   string `json:"signature"`
}

// Export writes matching rows to events-<export id>.jsonl and publishes
// their signed manifest as manifest.json. The caller supplies the ledger
// reader and Ed25519 signing key; verification uses the public key. A zero
// limit selects all matching rows, including for compliance exports and
// restore drills. A positive limit selects that many newest rows.
//
// Rows use a unique file per export and bounded streaming memory.
// Publication atomically replaces only the manifest. Concurrent exports can
// publish in either order without combining one export's manifest with
// another's rows. A failed export does not overwrite files in an
// already-published bundle.
//
//	events-<export id>.jsonl
//	manifest.json
func Export(
	ctx context.Context,
	reader RowSource,
	signer ed25519.PrivateKey,
	keyID string,
	filter QueryFilter,
	dir string,
) (*ExportManifest, error) {
	if reader == nil {
		return nil, errAuditExportReaderRequired
	}

	if signer == nil || keyID == "" {
		return nil, errAuditExportSigningKeyRequired
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		slog.ErrorContext(ctx, "audit.export.mkdir_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("audit export mkdir: %w", err)
	}

	exportID := uuid.Must(uuid.NewV7())
	eventsName := exportEventsFileName(exportID)
	eventsPath := filepath.Join(dir, eventsName)

	activity := beginExportActivity(ctx, dir)
	defer activity.end()

	rowCount, fileDigest, err := writeExportRows(ctx, reader, filter, eventsPath)
	if err != nil {
		return nil, err
	}

	manifest := &ExportManifest{
		ExportID:    exportID,
		OrgID:       filter.OrgID,
		Oldest:      filter.Oldest,
		Latest:      filter.Latest,
		RowCount:    rowCount,
		EventsFile:  eventsName,
		FileSHA256:  fileDigest,
		SignatureBy: keyID,
		Signature:   "",
	}
	signable, err := exportSignableManifest(manifest)
	if err != nil {
		_ = os.Remove(eventsPath)

		return nil, err
	}

	sig := ed25519.Sign(signer, signable)
	manifest.Signature = hex.EncodeToString(sig)

	if err := publishExportManifest(ctx, dir, exportID, manifest); err != nil {
		_ = os.Remove(eventsPath)

		return nil, err
	}

	// Persist the manifest rename before deleting superseded rows. Power loss
	// after durable deletion but before a durable rename could restore an old
	// manifest without its rows. Sync failure preserves all rows for recovery.
	if err := syncExportDirectory(dir); err != nil {
		return nil, err
	}

	// Release writer activity before trying exclusive reclamation.
	activity.end()
	reclaimAbandonedExportFiles(ctx, dir)

	return manifest, nil
}
