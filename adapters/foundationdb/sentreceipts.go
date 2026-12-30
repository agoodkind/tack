package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/telemetry"
)

// outboxClearRange validates mark and returns the key range from the start
// of the operator outbox through mark.
func outboxClearRange(ctx context.Context, mark []byte) (fdb.KeyRange, error) {
	if err := checkOutboxMark(ctx, mark); err != nil {
		return fdb.KeyRange{}, err
	}

	end, err := fdb.Strinc(mark)
	if err != nil {
		return fdb.KeyRange{}, auditReadFailure(
			ctx,
			"find the end of the delivered outbox entries",
			uuid.Nil,
			err,
		)
	}

	return fdb.KeyRange{Begin: fdb.Key(opsOutboxPrefix()), End: fdb.Key(end)}, nil
}

// ClearThroughPublished deletes every outbox entry up to and including mark
// and marks matching read receipts as published in the same transaction.
//
// The relay calls ClearThroughPublished after the broker acknowledges those
// entries.
//
//   - Clearing through A preserves the later entry B.
func (s *OpsOutboxStore) ClearThroughPublished(
	ctx context.Context,
	mark []byte,
	reads []audit.PublishedRead,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.ops_outbox.clear_through_published")(&operationErr)
	operationErr = s.clearThroughPublished(ctx, mark, reads)

	return operationErr
}

func (s *OpsOutboxStore) clearThroughPublished(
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
		s.db,
		func(tr fdb.Transaction) error {
			tr.ClearRange(clearRange)

			return acknowledgeReads(tr, processClock{}.Now(), reads)
		},
	)
	if err != nil {
		return auditReadFailure(ctx, "clear delivered outbox entries", uuid.Nil, err)
	}

	return nil
}
