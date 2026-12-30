package audit

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	coreaudit "goodkind.io/tack/core/audit"
)

// ManifestParts reads one event's read manifest parts for one organization
// in index order.
//
// The first part precedes all later parts in the result.
//
//	[]ManifestPart{}
func (r *Reader) ManifestParts(
	ctx context.Context,
	orgID uuid.UUID,
	eventID uuid.UUID,
) ([]coreaudit.ManifestPart, error) {
	rows, err := r.queryLedger(
		ctx,
		`
		SELECT part_index, digest, payload FROM audit.event_parts
		 WHERE org_id = $1 AND event_id = $2
		 ORDER BY part_index ASC
	`,
		sql.Named("", orgID),
		sql.Named("", eventID),
	)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.reader.manifest_query_failed",
			slog.String("event_id", eventID.String()),
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("read audit event %s manifest parts: %w", eventID, err)
	}
	defer rows.Close()
	parts := make([]coreaudit.ManifestPart, 0)

	for rows.Next() {
		part := coreaudit.ManifestPart{Index: 0, Digest: "", Payload: nil}
		if err := rows.Scan(&part.Index, &part.Digest, &part.Payload); err != nil {
			slog.ErrorContext(
				ctx,
				"audit.reader.manifest_scan_failed",
				slog.String("event_id", eventID.String()),
				slog.String("err", err.Error()),
			)

			return nil, fmt.Errorf("scan audit event %s manifest parts: %w", eventID, err)
		}

		parts = append(parts, part)
	}

	if err := rows.Err(); err != nil {
		slog.ErrorContext(
			ctx,
			"audit.reader.manifest_scan_failed",
			slog.String("event_id", eventID.String()),
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("read audit event %s manifest part rows: %w", eventID, err)
	}

	return parts, nil
}
