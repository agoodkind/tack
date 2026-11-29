package foundationdb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"

	"goodkind.io/tack/internal/audit"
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
	errRevisionAuditMode = errors.New("unsupported audit revision mode")
	errRevisionEventSize = errors.New("event exceeds the single event size limit")
	errMissingRevision   = errors.New("missing audit revision")
	errRevisionDigest    = errors.New("audit revision failed digest verification")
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

// ReadRevision returns the original encoded record and verifies its digest.
//
// Pass the event's organization ID and one of its nonempty record digests.
//
//	before, err := stores.ReadRevision(ctx, orgID, event.Delta.BeforeSHA256)
func (s *Stores) ReadRevision(ctx context.Context, orgID uuid.UUID, digest string) ([]byte, error) {
	prefix := tuple.Tuple{keyAuditRevision, orgID.String(), digest}
	recordRange, err := fdb.PrefixRange(withPrefix(prefix.Pack()))
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.revision.range_failed",
			slog.String("digest", digest),
			slog.Any("err", err),
		)

		return nil, fmt.Errorf("build revision range for %s: %w", digest, err)
	}

	var record []byte
	err = runNodeReadTransaction(
		ctx,
		s.db,
		"read revision "+digest,
		func(transaction fdb.Transaction) error {
			chunks, err := transaction.GetRange(recordRange, fdb.RangeOptions{}).GetSliceWithError()
			if err != nil {
				slog.ErrorContext(
					ctx,
					"audit.revision.read_failed",
					slog.String("digest", digest),
					slog.Any("err", err),
				)

				return fmt.Errorf("read org %s revision %s: %w", orgID, digest, err)
			}

			record = record[:0]

			for _, chunk := range chunks {
				record = append(record, chunk.Value...)
			}

			return nil
		},
	)
	if err != nil {
		return nil, err
	}

	if len(record) == 0 {
		slog.ErrorContext(
			ctx,
			"audit.revision.missing",
			slog.String("digest", digest),
			slog.Any("err", errMissingRevision),
		)

		return nil, fmt.Errorf("org %s digest %s: %w", orgID, digest, errMissingRevision)
	}

	sum := sha256.Sum256(record)
	if hex.EncodeToString(sum[:]) != digest {
		slog.ErrorContext(
			ctx,
			"audit.revision.digest_mismatch",
			slog.String("digest", digest),
			slog.Any("err", errRevisionDigest),
		)

		return nil, fmt.Errorf("org %s digest %s: %w", orgID, digest, errRevisionDigest)
	}

	return record, nil
}
