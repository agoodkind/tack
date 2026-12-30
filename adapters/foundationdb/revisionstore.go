package foundationdb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
)

const (
	// The mode key stores the activation marker.
	keyAuditRevisionMode = "audit_revision_mode"
	// The revision key stores record bytes for an org, digest, and chunk index.
	keyAuditRevision = "audit_revision"
	// Each chunk fits under FoundationDB's value size limit.
	revisionChunkSize = 64 << 10
	// The presence of the marker enables digest events for all writers.
	revisionAuditMarker = "3"
)

var (
	errRevisionAuditMode  = errors.New("unsupported audit revision mode")
	errRevisionEventSize  = errors.New("event exceeds the single event size limit")
	errRevisionNotEnabled = errors.New("finish the TiDB ledger cutover before starting writers")
)

// EnableRevisionAudit switches future FoundationDB changes to digest events.
//
// In-flight writers that read the previous mode retry their transaction.
//
//	Before activation: record edit and event with record values.
//	After activation: record edit, stored revisions, and event with their digests.
func (s *Stores) EnableRevisionAudit(ctx context.Context) error {
	return runNodeMutation(
		ctx,
		s.db,
		"enable revision audit",
		func(transaction fdb.Transaction) error {
			transaction.Set(revisionAuditModeKey(), []byte(revisionAuditMarker))

			return nil
		},
	)
}

// RequireRevisionAudit checks the FoundationDB cutover marker.
//
// A TiDB application checks the marker before serving writes.
//
// - With the marker absent, RequireRevisionAudit returns an error that
// tells the operator to finish the TiDB ledger cutover. - After
// EnableRevisionAudit commits, RequireRevisionAudit returns nil. - If the
// marker contains an unsupported value, RequireRevisionAudit rejects it.
//
//   - A missing marker prevents the cutover check from succeeding.
func (s *Stores) RequireRevisionAudit(ctx context.Context) error {
	check := func(transaction fdb.Transaction) error {
		enabled, err := revisionAuditEnabled(ctx, transaction)
		if err != nil {
			return err
		}

		if !enabled {
			return errRevisionNotEnabled
		}

		return nil
	}

	return runNodeReadTransaction(ctx, s.db, "check revision audit", check)
}

func revisionAuditModeKey() fdb.Key {
	return fdb.Key(withPrefix(tuple.Tuple{keyAuditRevisionMode}.Pack()))
}

func revisionAuditEnabled(ctx context.Context, transaction fdb.Transaction) (bool, error) {
	raw, err := transaction.Get(revisionAuditModeKey()).Get()
	if err != nil {
		slog.ErrorContext(ctx, "audit.revision.mode_read_failed", slog.Any("err", err))

		return false, fmt.Errorf("read the audit revision activation marker: %w", err)
	}

	if raw == nil {
		return false, nil
	}

	if string(raw) != revisionAuditMarker {
		slog.ErrorContext(ctx, "audit.revision.mode_invalid", slog.Any("err", errRevisionAuditMode))

		return false, fmt.Errorf("%w %q", errRevisionAuditMode, raw)
	}

	return true, nil
}

func appendRevisionChange(
	ctx context.Context,
	outbox *OutboxWriter,
	operation audit.Event,
	change audit.Change,
	completedAt time.Time,
) error {
	event, err := audit.RevisionEvent(operation, change, completedAt)
	if err != nil {
		return changeEncodingFailure(ctx, "build", change.EventID, err)
	}

	payload, err := audit.MarshalEvent(event)
	if err != nil {
		return changeEncodingFailure(ctx, "encode", event.EventID, err)
	}

	if len(payload) > audit.EventPartMaxBytes {
		return changeEncodingFailure(ctx, "encode", event.EventID, errRevisionEventSize)
	}

	saveRevision(outbox.tr, event.Context.OrgID, event.Delta.BeforeSHA256, change.Before)
	saveRevision(outbox.tr, event.Context.OrgID, event.Delta.AfterSHA256, change.After)

	return outbox.WriteEventJSON(ctx, payload)
}

func saveRevision(transaction fdb.Transaction, orgID uuid.UUID, digest string, value []byte) {
	for start := 0; start < len(value); start += revisionChunkSize {
		key := tuple.Tuple{keyAuditRevision, orgID.String(), digest, start / revisionChunkSize}
		end := min(start+revisionChunkSize, len(value))
		transaction.Set(fdb.Key(withPrefix(key.Pack())), value[start:end])
	}
}
