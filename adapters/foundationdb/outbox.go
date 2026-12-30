package foundationdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/telemetry"
)

// OpsOutboxStore reads and clears operator-command audit events in
// FoundationDB. A command appends its event inside the same transaction as
// the change it makes, so the change and its ledger record commit together;
// the relay in the audit-consumer drains what this store returns.
type OpsOutboxStore struct {
	db fdb.Database
}

// NewOpsOutboxStore returns an operator-command audit outbox store over db.
//
// The relay can read events in commit order.
//
//   - Two commits give the relay two ordered marks.
func NewOpsOutboxStore(db fdb.Database) *OpsOutboxStore {
	return &OpsOutboxStore{db: db}
}

// OutboxEntry is one operator-command audit event waiting for relay
// delivery.
type OutboxEntry struct {
	// Mark is the raw versionstamped key. It orders entries by commit and
	// names the point a later ClearThrough deletes up to.
	Mark []byte
	// Event is the audit event JSON payload. This package does not decode it,
	// because the audit package owns the event shape and importing it here
	// would invert the dependency.
	Event json.RawMessage
	// CommitVersion is the versionstamp in Mark as 24 hexadecimal
	// characters. Its lexical order is the commit order of the entries.
	CommitVersion string
}

// ReadOutboxFrom reads up to limit events committed after mark, in commit
// order.
//
// A nil mark starts at the beginning of the outbox.
//
//   - A read after mark A excludes the entry at A.
func (s *OpsOutboxStore) ReadOutboxFrom(
	ctx context.Context,
	mark []byte,
	limit int,
) ([]OutboxEntry, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.ops_outbox.read")(&operationErr)
	entries, operationErr := s.readOutboxFrom(ctx, mark, limit)

	return entries, operationErr
}

// outboxEntries decodes each key's commit version and copies each key and
// value into an OutboxEntry. The caller must not retain the transaction's
// buffers after the transaction ends.
func outboxEntries(ctx context.Context, keyValues []fdb.KeyValue) ([]OutboxEntry, error) {
	entries := make([]OutboxEntry, 0, len(keyValues))
	for _, keyValue := range keyValues {
		commitVersion, err := outboxCommitVersion(ctx, keyValue.Key)
		if err != nil {
			return nil, err
		}

		entries = append(
			entries,
			OutboxEntry{
				Mark:          append([]byte(nil), keyValue.Key...),
				Event:         append(json.RawMessage(nil), keyValue.Value...),
				CommitVersion: commitVersion,
			},
		)
	}

	return entries, nil
}

func (s *OpsOutboxStore) readOutboxFrom(
	ctx context.Context,
	mark []byte,
	limit int,
) ([]OutboxEntry, error) {
	outboxRange, rangeErr := fdb.PrefixRange(opsOutboxPrefix())
	if rangeErr != nil {
		slog.ErrorContext(
			ctx,
			"ops_outbox.read_prefix_failed",
			slog.String("err", rangeErr.Error()),
		)

		return nil, fmt.Errorf("ops outbox prefix range: %w", rangeErr)
	}

	begin := fdb.FirstGreaterOrEqual(outboxRange.Begin)
	if len(mark) > 0 {
		if err := checkOutboxMark(ctx, mark); err != nil {
			return nil, err
		}

		begin = fdb.FirstGreaterThan(fdb.Key(mark))
	}

	readRange := fdb.SelectorRange{Begin: begin, End: fdb.FirstGreaterOrEqual(outboxRange.End)}

	// db.ReadTransact is unavailable here for the same reason ClearThrough
	// avoids db.Transact: its closure must return an empty interface, and the
	// repo's staticcheck rule refuses a new one. This is that retry loop
	// spelled out, over a read transaction.
	transaction, transactionErr := s.db.CreateTransaction()
	if transactionErr != nil {
		slog.ErrorContext(
			ctx,
			"ops_outbox.read_transaction_failed",
			slog.String("err", transactionErr.Error()),
		)

		return nil, fmt.Errorf("create ops outbox read transaction: %w", transactionErr)
	}
	defer transaction.Cancel()

	for {
		keyValues, readErr := transaction.
			GetRange(
				readRange,
				fdb.RangeOptions{Limit: limit},
			).
			GetSliceWithError()
		if readErr == nil {
			return outboxEntries(ctx, keyValues)
		}

		var fdbErr fdb.Error
		if !errors.As(readErr, &fdbErr) {
			slog.ErrorContext(ctx, "ops_outbox.read_failed", slog.String("err", readErr.Error()))

			return nil, fmt.Errorf("read ops outbox: %w", readErr)
		}

		if retryErr := transaction.OnError(fdbErr).Get(); retryErr != nil {
			slog.ErrorContext(
				ctx,
				"ops_outbox.read_retry_failed",
				slog.String("err", retryErr.Error()),
			)

			return nil, fmt.Errorf("retry read ops outbox: %w", retryErr)
		}
	}
}
