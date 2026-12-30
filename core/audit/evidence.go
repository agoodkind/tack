package audit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
)

// errManifestPartSource reports that an export row source cannot provide
// read manifest parts.
var errManifestPartSource = errors.New(
	"audit export: the row source does not provide read manifest parts",
)

// ManifestPart represents one permanent read manifest part in an export row.
// It contains the part index, a JSON array of read targets, and the SHA-256
// digest of that payload.
type ManifestPart struct {
	Index   uint32 `json:"index"`
	Digest  string `json:"digest"`
	Payload []byte `json:"payload"`
}

// manifestPartSource lets an export row source provide read manifest parts.
type manifestPartSource interface {
	ManifestParts(ctx context.Context, orgID, eventID uuid.UUID) ([]ManifestPart, error)
}

// attachManifestParts adds read manifest parts to an export row that
// declares them. It requires the row source to implement manifestPartSource.
func attachManifestParts(ctx context.Context, source RowSource, row *Row) error {
	if row.Context.Read == nil || row.Context.Read.ManifestParts == 0 {
		return nil
	}

	parts, ok := source.(manifestPartSource)
	if !ok {
		return errManifestPartSource
	}

	manifest, err := parts.ManifestParts(ctx, row.OrgID, row.EventID)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.export.manifest_read_failed",
			slog.String("event_id", row.EventID.String()),
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("export audit event %s manifest parts: %w", row.EventID, err)
	}

	row.ManifestParts = manifest

	return nil
}

// manifestViolation returns the first read manifest failure or an empty
// string when its checks pass. It checks evidence, part order, count,
// payloads, and digests. The row hash covers the manifest digest and part
// count in the context; the payload digest check authenticates that manifest
// root.
func manifestViolation(row Row) string {
	read := row.Context.Read
	if read == nil || (read.ManifestParts == 0 && read.ManifestSHA256 == "") {
		if len(row.ManifestParts) > 0 {
			return "does not declare read manifest evidence for its parts"
		}

		return ""
	}

	validator := NewManifestValidator()

	for _, part := range row.ManifestParts {
		if violation := validator.Add(part, false); violation != "" {
			return violation
		}
	}

	return validator.Finish(read, false)
}
