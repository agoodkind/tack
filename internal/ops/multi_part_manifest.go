package ops

import (
	"context"
	"fmt"
	"log/slog"

	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

// runAuditManifestParts reads and writes manifest part indexes and digests
// without loading payloads.
func runAuditManifestParts(
	ctx context.Context,
	factory *cli.Factory,
	input auditManifestPartsInput,
	sink clispec.ResultSink,
) error {
	orgID, err := parseAuditManifestUUID(ctx, "--org", input.Org)
	if err != nil {
		return err
	}

	eventID, err := parseAuditManifestUUID(ctx, "--event-id", input.EventID)
	if err != nil {
		return err
	}

	reader, err := factory.OpenAuditReader(ctx)
	if err != nil {
		// Omit the reader error, which can contain text from AUDIT_READER_DSN.
		slog.ErrorContext(
			ctx,
			"audit.manifest_parts_reader_failed",
			slog.String("err", "the ledger reader did not open"),
		)

		return &opsError{
			message: auditManifestPartsCommand + ": open the ledger reader: check AUDIT_READER_DSN",
		}
	}
	defer reader.Close()
	if input.VerifyPayloads {
		verification, err := reader.VerifyManifest(ctx, orgID, eventID)
		if err != nil {
			return fmt.Errorf("%s: verify event %s: %w", auditManifestPartsCommand, eventID, err)
		}

		result := auditManifestVerificationResult{
			ResultMarker: clispec.ResultMarker{},
			Command:      "ops.audit.manifest_parts",
			OrgID:        orgID,
			EventID:      eventID,
			Verification: verification,
		}
		if err := clispec.WriteJSONValue(ctx, sink, result); err != nil {
			return fmt.Errorf("%s: write the verification: %w", auditManifestPartsCommand, err)
		}

		return nil
	}

	parts, err := reader.ManifestPartDigests(ctx, orgID, eventID)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.manifest_parts_failed",
			slog.String("event_id", eventID.String()),
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("%s %s: %w", auditManifestPartsCommand, eventID, err)
	}

	entries := make([]auditManifestPartEntry, 0, len(parts))
	for _, part := range parts {
		entries = append(entries, auditManifestPartEntry{Index: part.Index, Digest: part.Digest})
	}

	slog.InfoContext(
		ctx,
		"audit.manifest_parts_read",
		slog.String("event_id", eventID.String()),
		slog.Int("part_count", len(entries)),
	)
	result := auditManifestPartsResult{
		ResultMarker: clispec.ResultMarker{},
		Command:      "ops.audit.manifest_parts",
		OrgID:        orgID,
		EventID:      eventID,
		PartCount:    len(entries),
		Parts:        entries,
	}
	if err := clispec.WriteJSONValue(ctx, sink, result); err != nil {
		slog.ErrorContext(
			ctx,
			"audit.manifest_parts_report_failed",
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("%s: write the result: %w", auditManifestPartsCommand, err)
	}

	return nil
}
