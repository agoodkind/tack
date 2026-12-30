package foundationdb

import (
	"context"
	"encoding/json"

	"github.com/apple/foundationdb/bindings/go/src/fdb"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/telemetry"
)

// ReadOutboxFrom reads up to limit entries after mark in commit order
// without checking the lease.
//
// A nil mark starts at the beginning of the outbox.
//
//   - A read after mark A excludes the entry at A.
func (l *LeasedOpsOutbox) ReadOutboxFrom(
	ctx context.Context,
	mark []byte,
	limit int,
) ([]OutboxEntry, error) {
	return l.store.ReadOutboxFrom(ctx, mark, limit)
}

// ClearThrough deletes outbox entries up to and including mark only when
// the caller owns the relay lease.
//
// It returns ErrRelayLeaseLost if the lease is absent or another relay owns
// it.
//
//   - Clearing through A preserves the later entry B.
func (l *LeasedOpsOutbox) ClearThrough(ctx context.Context, mark []byte) error {
	return l.ClearThroughPublished(ctx, mark, nil)
}

// ClearThroughPublished checks lease ownership, deletes entries through
// mark, and acknowledges matching read receipts in one transaction.
//
// It returns ErrRelayLeaseLost without clearing entries if the caller does
// not own the lease. A takeover after the lease read forces the clear
// transaction to retry and check the new owner.
//
//   - Clearing through A preserves the later entry B.
func (l *LeasedOpsOutbox) ClearThroughPublished(
	ctx context.Context,
	mark []byte,
	reads []audit.PublishedRead,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.ops_outbox.leased_clear_through")(&operationErr)
	operationErr = l.clearThroughPublished(ctx, mark, reads)

	return operationErr
}

// readRelayLease reads and decodes the lease in tr and reports whether the
// lease exists.
func readRelayLease(tr fdb.Transaction) (relayLeaseRecord, bool, error) {
	var lease relayLeaseRecord
	encoded, err := tr.Get(opsOutboxRelayLeaseKey()).Get()
	if err != nil {
		return lease, false, auditReadStepFailure("read the relay lease", err)
	}

	if len(encoded) == 0 {
		return lease, false, nil
	}

	if err := json.Unmarshal(encoded, &lease); err != nil {
		return lease, false, auditReadStepFailure("decode the relay lease", err)
	}

	return lease, true, nil
}

// writeRelayLease encodes lease as JSON and writes it in tr.
func writeRelayLease(transaction fdb.Transaction, lease relayLeaseRecord) error {
	encoded, err := json.Marshal(lease)
	if err != nil {
		return auditReadStepFailure("encode the relay lease", err)
	}

	transaction.Set(opsOutboxRelayLeaseKey(), encoded)

	return nil
}

func (l *LeasedOpsOutbox) clearThroughPublished(
	ctx context.Context,
	mark []byte,
	reads []audit.PublishedRead,
) error {
	var err error
	if len(mark) == 0 {
		return nil
	}

	clearRange, err := outboxClearRange(ctx, mark)
	if err != nil {
		return err
	}

	err = transactAuditRead(
		ctx,
		l.store.db,
		func(transaction fdb.Transaction) error {
			lease, found, readErr := readRelayLease(transaction)
			if readErr != nil {
				return readErr
			}

			if !found || lease.Owner != l.owner {
				return ErrRelayLeaseLost
			}

			transaction.ClearRange(clearRange)

			return acknowledgeReads(transaction, processClock{}.Now(), reads)
		},
	)
	if err != nil {
		return auditReadFailure(
			ctx,
			"clear delivered outbox entries under the relay lease",
			l.owner,
			err,
		)
	}

	return nil
}
