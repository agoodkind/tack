package ops

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"

	"goodkind.io/tack/core/domain"
)

func verifyRepairExport(
	ctx context.Context,
	entry NodeIntegrityEntry,
	manifestDigest string,
) (string, error) {
	encoded, err := os.ReadFile(entry.Delete.ExportFile)
	if err != nil {
		return "", repairExportFailure(ctx, entry, err)
	}

	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	var document repairExportDocument
	if err := decoder.Decode(&document); err != nil {
		return "", repairExportFailure(ctx, entry, err)
	}

	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return "", repairExportRefused(
			ctx,
			entry,
			fmt.Sprintf(
				"export file %q does not end after the export document",
				entry.Delete.ExportFile,
			),
			domain.ErrConflict,
		)
	}

	if document.NodeID != entry.NodeID || document.RepairID != entry.RepairID ||
		document.ManifestDigest != manifestDigest ||
		document.PrimaryDigest != entry.Source.PrimaryDigest ||
		primaryDigest(document.Primary) != entry.Source.PrimaryDigest {
		return "", repairExportRefused(
			ctx,
			entry,
			fmt.Sprintf(
				"export file %q does not record the frozen source",
				entry.Delete.ExportFile,
			),
			domain.ErrConflict,
		)
	}

	sum := sha256.Sum256(encoded)

	return hex.EncodeToString(sum[:]), nil
}

func repairExportRefused(
	ctx context.Context,
	entry NodeIntegrityEntry,
	reason string,
	sentinel error,
) error {
	wrapped := fmt.Errorf(
		"export node %s for repair %s: %s: %w",
		entry.NodeID,
		entry.RepairID,
		reason,
		sentinel,
	)
	slog.ErrorContext(
		ctx,
		"repair.export_refused",
		slog.String("err", wrapped.Error()),
		slog.String("repair_id", entry.RepairID),
		slog.String("node_id", entry.NodeID.String()),
	)

	return wrapped
}

func repairExportFailure(ctx context.Context, entry NodeIntegrityEntry, err error) error {
	wrapped := fmt.Errorf("export node %s for repair %s: %w", entry.NodeID, entry.RepairID, err)
	slog.ErrorContext(
		ctx,
		"repair.export_failed",
		slog.String("err", wrapped.Error()),
		slog.String("repair_id", entry.RepairID),
		slog.String("node_id", entry.NodeID.String()),
	)

	return wrapped
}
