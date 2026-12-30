package foundationdb

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
)

// RecoverExpired saves an incomplete event and a terminal receipt for up to
// limit expired pending reads in bucket.
//
// Each read uses a separate transaction that rechecks pending state and the
// indexed lease deadline and saves the receipt with an incremented
// generation. A stale owner then receives ErrReadOwnerLost from renewal and
// finalization. Recovery never reruns the read.
//
//   - A limit of 10 permits at most 10 recovery events.
func (s *AuditReadStore) RecoverExpired(
	ctx context.Context,
	bucket uint16,
	limit int,
) (int, error) {
	if bucket >= audit.ReadRecoveryBuckets {
		return 0, auditReadFailure(
			ctx,
			"recover audit reads",
			uuid.Nil,
			fmt.Errorf("bucket %d %w", bucket, errIsOutOfRange),
		)
	}

	var candidates []fdb.KeyValue
	err := transactAuditRead(
		ctx,
		s.db,
		func(tr fdb.Transaction) error {
			due := auditReadDueRange(keyAuditReadExpiry, bucket, s.clock.Now())
			keyValues, err := tr.Snapshot().GetRange(
				due,
				fdb.RangeOptions{Limit: limit},
			).GetSliceWithError()
			if err != nil {
				return auditReadStepFailure("read audit read expiry keys", err)
			}

			candidates = keyValues

			return nil
		},
	)
	if err != nil {
		return 0, auditReadFailure(ctx, "scan expired audit reads", uuid.Nil, err)
	}

	recovered := 0

	for _, candidate := range candidates {
		deadline, eventID, err := unpackAuditReadTimeKey(candidate.Key)
		if err != nil {
			return recovered, auditReadFailure(
				ctx,
				"decode an audit read expiry key",
				uuid.Nil,
				err,
			)
		}

		saved, err := s.recoverOne(ctx, bucket, deadline, eventID)
		if err != nil {
			return recovered, auditReadFailure(ctx, "recover audit read", eventID, err)
		}

		if saved {
			recovered++
		}
	}

	return recovered, nil
}

// recoverOne recovers one expired pending read. It clears an expiry key when
// pending state does not exist or the lease deadline differs. It skips a
// read when a renewal has extended its lease beyond the current time.
func (s *AuditReadStore) recoverOne(
	ctx context.Context,
	bucket uint16,
	deadline int64,
	eventID uuid.UUID,
) (bool, error) {
	saved := false
	err := transactAuditRead(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			saved = false
			pending, found, err := readAuditRecord[auditReadPending](
				transaction,
				auditReadPendingKey(eventID),
			)
			if err != nil {
				return err
			}

			if !found || pending.LeaseDeadline.UnixNano() != deadline {
				transaction.Clear(auditReadExpiryKey(bucket, time.Unix(0, deadline), eventID))

				return nil
			}

			now := s.clock.Now()
			if pending.LeaseDeadline.After(now) {
				return nil
			}

			var template audit.Event
			if err := json.Unmarshal(pending.Template, &template); err != nil {
				return auditReadStepFailure("decode the pending template", err)
			}

			event, encoded, err := audit.EncodeIncompleteRead(template, now)
			if err != nil {
				return auditReadStepFailure("encode the incomplete event", err)
			}

			if err := NewOutboxWriter(transaction).WriteEncodedEvent(ctx, encoded); err != nil {
				return err
			}

			clearPending(transaction, eventID, pending)
			saved = true

			return writeAuditRecord(
				transaction,
				auditReadReceiptKey(eventID),
				auditReadReceipt{
					PublishedAt: time.Time{},
					Owner:       pending.Owner,
					Generation:  pending.Generation + 1,
					Digest:      encoded.TransportDigest,
					Outcome:     event.Outcome,
				},
			)
		},
	)

	return saved, err
}
