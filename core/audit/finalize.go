package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
)

// publishExportManifest synchronizes a staged manifest before atomically
// replacing the published name. It does not unlink the existing manifest
// first. Rename failures preserve the published file and return an error.
func publishExportManifest(
	ctx context.Context,
	dir string,
	exportID uuid.UUID,
	manifest *ExportManifest,
) error {
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("audit export marshal manifest: %w", err)
	}

	published := filepath.Join(dir, exportManifestFile)
	staged := stagedExportPath(published, exportID)
	if err := writeSyncedFile(staged, manifestBytes, 0o600); err != nil {
		_ = os.Remove(staged)
		slog.ErrorContext(
			ctx,
			"audit.export.publish_failed",
			slog.String("path", staged),
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("audit export write manifest: %w", err)
	}

	if err := os.Rename(staged, published); err != nil {
		_ = os.Remove(staged)
		slog.ErrorContext(
			ctx,
			"audit.export.publish_failed",
			slog.String("path", published),
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("audit export publish manifest: %w", err)
	}

	return nil
}

// exportSignableManifest encodes all signed fields for both signing and
// verification. Keep events_file last and omit it when empty to reproduce
// older manifests' signed bytes while signing each newer rows file name.
func exportSignableManifest(manifest *ExportManifest) ([]byte, error) {
	signable, err := json.Marshal(
		struct {
			ExportID    uuid.UUID `json:"export_id"`
			OrgID       uuid.UUID `json:"org_id"`
			Oldest      time.Time `json:"oldest"`
			Latest      time.Time `json:"latest"`
			RowCount    int       `json:"row_count"`
			FileSHA256  string    `json:"file_sha256"`
			SignatureBy string    `json:"signing_key_id"`
			EventsFile  string    `json:"events_file,omitempty"`
		}{
			ExportID:    manifest.ExportID,
			OrgID:       manifest.OrgID,
			Oldest:      manifest.Oldest,
			Latest:      manifest.Latest,
			RowCount:    manifest.RowCount,
			FileSHA256:  manifest.FileSHA256,
			SignatureBy: manifest.SignatureBy,
			EventsFile:  manifest.EventsFile,
		},
	)
	if err != nil {
		slog.Error("audit.export.encode_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("encode signed manifest %s: %w", manifest.ExportID, err)
	}

	return signable, nil
}
