package audit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
)

var errRevisionReaderRequired = errors.New(
	"derive the last change of a format 3 row with a revision reader",
)

// AddRevision reads record versions and compares the changed fields.
//
// Relationship reports only need to know which version
// exists. Rows in earlier formats still supply their own change values.
//
// Example:
//
//	if err := deriver.AddRevision(ctx, row, stores.ReadRevision); err != nil {
//		return err
//	}
func (deriver *LastChangeDeriver) AddRevision(
	ctx context.Context,
	row Row,
	readRevision func(context.Context, uuid.UUID, string) ([]byte, error),
) error {
	if row.Context.AuditFormatVersion != AuditFormatRevision {
		return deriver.Add(row)
	}

	if err := validateStoredEvent(exportEvent(row)); err != nil {
		slog.ErrorContext(
			ctx,
			"audit.revision.invalid_event",
			slog.String("event_id", row.EventID.String()),
			slog.Any("err", err),
		)

		return fmt.Errorf("read revision for audit event %s: %w", row.EventID, err)
	}

	target := row.Context.Target
	if target.Kind != TargetKindNode || target.ID != deriver.nodeID {
		return deriver.add(row)
	}

	delta, err := revisionDelta(ctx, row, readRevision)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.revision.join_failed",
			slog.String("event_id", row.EventID.String()),
			slog.Any("err", err),
		)

		return fmt.Errorf("read revision for audit event %s: %w", row.EventID, err)
	}

	row.Delta = delta

	return deriver.add(row)
}

func revisionDelta(
	ctx context.Context,
	row Row,
	readRevision func(context.Context, uuid.UUID, string) ([]byte, error),
) (*Delta, error) {
	var delta Delta
	if digest := row.Delta.BeforeSHA256; digest != "" {
		before, err := readRevision(ctx, row.OrgID, digest)
		if err != nil {
			return nil, err
		}

		delta.Before = before
	}

	if digest := row.Delta.AfterSHA256; digest != "" {
		after, err := readRevision(ctx, row.OrgID, digest)
		if err != nil {
			return nil, err
		}

		delta.After = after
	}

	changed, err := changedFields(delta.Before, delta.After)
	if err != nil {
		return nil, err
	}

	delta.Changed = changed

	return &delta, nil
}
