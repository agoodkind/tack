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
	"goodkind.io/tack/core/clock"
)

// CleanupPublished deletes up to limit published receipts in bucket after
// audit.ReadReceiptRetention has elapsed since publication.
//
// Each call scans a single cleanup bucket.
//
//   - A receipt within its retention period survives cleanup.
func (s *AuditReadStore) CleanupPublished(
	ctx context.Context,
	bucket uint16,
	limit int,
) (int, error) {
	if bucket >= audit.ReadRecoveryBuckets {
		return 0, auditReadFailure(
			ctx,
			"clean up audit read receipts",
			uuid.Nil,
			fmt.Errorf("bucket %d %w", bucket, errIsOutOfRange),
		)
	}

	deleted := 0
	err := transactAuditRead(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			deleted = 0
			due := auditReadDueRange(
				keyAuditReadCleanup,
				bucket,
				s.clock.Now().Add(-audit.ReadReceiptRetention),
			)
			entries, err := transaction.GetRange(
				due,
				fdb.RangeOptions{Limit: limit},
			).GetSliceWithError()
			if err != nil {
				return auditReadStepFailure("read audit read cleanup keys", err)
			}

			for _, entry := range entries {
				published, eventID, err := unpackAuditReadTimeKey(entry.Key)
				if err != nil {
					return err
				}

				receipt, found, err := readAuditRecord[auditReadReceipt](
					transaction,
					auditReadReceiptKey(eventID),
				)
				if err != nil {
					return err
				}

				if found && !receipt.PublishedAt.IsZero() &&
					receipt.PublishedAt.UnixNano() == published {
					transaction.Clear(auditReadReceiptKey(eventID))
					deleted++
				}

				transaction.Clear(entry.Key)
			}

			return nil
		},
	)
	if err != nil {
		return 0, auditReadFailure(ctx, "clean up audit read receipts", uuid.Nil, err)
	}

	return deleted, nil
}

// unpackAuditReadTimeKey returns the time and event ID of an expiry or
// cleanup key.
func unpackAuditReadTimeKey(key fdb.Key) (int64, uuid.UUID, error) {
	values, err := tuple.Unpack(stripPrefix(key))
	if err != nil {
		return 0, uuid.Nil, auditReadStepFailure("unpack audit read key", err)
	}

	if len(values) != auditTimeFields {
		wrapped := fmt.Errorf("audit read key has %d %w", len(values), errTupleValuesInsteadOf4)
		slog.Error("foundationdb.unpack_audit_read_time_key_failed", slog.Any("err", wrapped))

		return 0, uuid.Nil, wrapped
	}

	instant, isInstant := values[2].(int64)
	text, isText := values[3].(string)
	if !isInstant || !isText {
		return 0, uuid.Nil, errAuditReadKeyDoesNotEndWithATimeAndAnEventID
	}

	eventID, err := uuid.Parse(text)
	if err != nil {
		return 0, uuid.Nil, auditReadStepFailure("parse audit read key event ID", err)
	}

	return instant, eventID, nil
}

// transactAuditRead calls apply and commits the transaction. It retries
// retryable FoundationDB errors. Each attempt limits its timeout to
// auditReadTransactionTimeout and the time left before the context deadline.
// It returns other errors from apply unchanged.
func transactAuditRead(
	ctx context.Context,
	db fdb.Database,
	apply func(fdb.Transaction) error,
) error {
	transaction, err := db.CreateTransaction()
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.read_lifecycle.transaction_failed",
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("create audit read transaction: %w", err)
	}
	defer transaction.Cancel()

	for {
		if err := ctx.Err(); err != nil {
			slog.ErrorContext(ctx, "audit.read_lifecycle.canceled", slog.String("err", err.Error()))

			return fmt.Errorf("audit read transaction: %w", err)
		}

		timeout := auditReadTransactionTimeout
		if deadline, exists := ctx.Deadline(); exists {
			timeout = max(time.Millisecond, min(timeout, deadline.Sub(clock.Now())))
		}

		if err := transaction.Options().SetTimeout(
			max(int64(timeout/time.Millisecond), 1),
		); err != nil {
			slog.ErrorContext(
				ctx,
				"audit.read_lifecycle.timeout_failed",
				slog.String("err", err.Error()),
			)

			return fmt.Errorf("set audit read transaction timeout: %w", err)
		}

		err := apply(transaction)
		if err == nil {
			if commitErr := transaction.Commit().Get(); commitErr != nil {
				err = auditReadStepFailure("commit audit read transaction", commitErr)
			}
		}

		if err == nil {
			return nil
		}

		var databaseError fdb.Error
		if !errors.As(err, &databaseError) {
			return err
		}

		if retryErr := transaction.OnError(databaseError).Get(); retryErr != nil {
			slog.ErrorContext(
				ctx,
				"audit.read_lifecycle.retry_failed",
				slog.String("err", retryErr.Error()),
			)

			return fmt.Errorf("retry audit read transaction: %w", retryErr)
		}
	}
}
