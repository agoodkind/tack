package foundationdb

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
)

// RenewRead updates the lease deadline and its expiry key only when the
// token's owner and generation match the pending read.
//
// The pending record and expiry key change together.
//
//   - A stale owner cannot extend the deadline.
func (s *AuditReadStore) RenewRead(ctx context.Context, token audit.ReadToken) error {
	err := transactAuditRead(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			pending, err := ownedPending(transaction, token)
			if err != nil {
				return err
			}

			transaction.Clear(
				auditReadExpiryKey(
					audit.ReadBucket(token.EventID),
					pending.LeaseDeadline,
					token.EventID,
				),
			)
			pending.LeaseDeadline = s.clock.Now().Add(audit.ReadLease)

			return writePending(transaction, token.EventID, pending)
		},
	)
	if err != nil {
		return auditReadFailure(ctx, "renew audit read", token.EventID, err)
	}

	return nil
}

// ownedPending requires pending state with the token's owner and generation.
func ownedPending(tr fdb.Transaction, token audit.ReadToken) (auditReadPending, error) {
	pending, found, err := readAuditRecord[auditReadPending](tr, auditReadPendingKey(token.EventID))
	if err != nil {
		return pending, err
	}

	if !found || pending.Owner != token.Owner || pending.Generation != token.Generation {
		return pending, audit.ErrReadOwnerLost
	}

	return pending, nil
}

// writePending saves the pending record and its expiry key.
func writePending(tr fdb.Transaction, eventID uuid.UUID, pending auditReadPending) error {
	if err := writeAuditRecord(tr, auditReadPendingKey(eventID), pending); err != nil {
		return err
	}

	tr.Set(auditReadExpiryKey(audit.ReadBucket(eventID), pending.LeaseDeadline, eventID), nil)

	return nil
}

// clearPending removes the pending record and its expiry key.
func clearPending(tr fdb.Transaction, eventID uuid.UUID, pending auditReadPending) {
	tr.Clear(auditReadPendingKey(eventID))
	tr.Clear(auditReadExpiryKey(audit.ReadBucket(eventID), pending.LeaseDeadline, eventID))
}

// auditReadStepFailure logs and wraps one failed step inside a lifecycle
// transaction.
func auditReadStepFailure(operation string, err error) error {
	wrapped := fmt.Errorf("%s: %w", operation, err)
	slog.Error(
		"audit.read_lifecycle.step_failed",
		slog.String("operation", operation),
		slog.String("err", wrapped.Error()),
	)

	return wrapped
}

// auditReadFailure logs and wraps one failed lifecycle operation.
func auditReadFailure(ctx context.Context, operation string, eventID uuid.UUID, err error) error {
	wrapped := fmt.Errorf("%s %s: %w", operation, eventID, err)
	slog.ErrorContext(
		ctx,
		"audit.read_lifecycle.failed",
		slog.String("operation", operation),
		slog.String("event_id", eventID.String()),
		slog.String("err", wrapped.Error()),
	)

	return wrapped
}
