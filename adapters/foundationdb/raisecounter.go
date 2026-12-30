package foundationdb

import (
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"math"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/telemetry"
)

// RaiseSequenceByKey raises counterKey to value without lowering it and
// reports whether the counter changed.
//
// When the counter changes, the transaction also writes one change event
// with the old and new counter values. It refuses to change the counter
// when ctx lacks a mutation operation.
//
//   - Raising 3 to 5 reports a change.
func (s *NodeStore) RaiseSequenceByKey(
	ctx context.Context,
	orgID uuid.UUID,
	counterKey string,
	value int64,
) (bool, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.raise_sequence_by_key")(&operationErr)
	raised, operationErr := s.raiseSequenceByKey(ctx, orgID, counterKey, value)

	return raised, operationErr
}

func readEncodedSequence(raw []byte) (int64, error) {
	if len(raw) < counterBytes {
		return 0, nil
	}

	value := binary.LittleEndian.Uint64(raw)
	if value > math.MaxInt64 {
		wrapped := fmt.Errorf("%w %d exceeds int64", errSequenceValue, value)
		slog.Error("foundationdb.read_sequence_failed", slog.Any("err", wrapped))

		return 0, wrapped
	}

	return int64(value), nil
}

func writeSequence(transaction fdb.Transaction, key fdb.Key, value int64) error {
	if value < 0 {
		wrapped := fmt.Errorf("%w %d is negative", errSequenceValue, value)
		slog.Error("foundationdb.write_sequence_failed", slog.Any("err", wrapped))

		return wrapped
	}

	buffer := make([]byte, counterBytes)
	binary.LittleEndian.PutUint64(buffer, uint64(value))
	transaction.Set(key, buffer)

	return nil
}

func (s *NodeStore) raiseSequenceByKey(
	ctx context.Context,
	orgID uuid.UUID,
	counterKey string,
	value int64,
) (bool, error) {
	var raised bool
	var err error
	_, raised, err = s.writeSequenceWithAudit(
		ctx,
		orgID,
		"node.raise_sequence_by_key",
		fdb.Key(sequenceByKeyKey(orgID, counterKey)),
		keySequenceTarget(orgID, counterKey),
		raiseSequence(value),
	)
	if err != nil {
		if searchFailureWasLogged(err) {
			return false, err
		}

		wrapped := fmt.Errorf("raise sequence for %q: %w", counterKey, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.raise_sequence_failed",
			slog.String("err", wrapped.Error()),
			slog.String("counter_key", counterKey),
		)

		return false, wrapped
	}

	return raised, nil
}

// writeSequenceWithAudit reads the mutation operation from ctx, then applies
// change to the counter at key in one committed transaction with its change
// event. It waits for the counter lock of key before it creates the first
// transaction and frees the lock after the last transaction ends. When a
// transaction times out after a conflict, runSequenceTransactions runs a new
// one. Every attempt clears the changes of the earlier attempt. The
// committed attempt writes the only change event.
func (s *NodeStore) writeSequenceWithAudit(
	ctx context.Context,
	orgID uuid.UUID,
	operation string,
	key fdb.Key,
	target audit.Target,
	change sequenceChange,
) (int64, bool, error) {
	changes, err := beginMutationAudit(ctx, orgID)
	if err != nil {
		return 0, false, err
	}

	release, err := s.sequenceLocks.acquire(ctx, key)
	if err != nil {
		return 0, false, err
	}
	defer release()
	var stored int64
	var changed bool
	err = runSequenceTransactions(
		ctx,
		s.db,
		operation,
		target,
		func(tr fdb.Transaction) error {
			var writeErr error
			stored, changed, writeErr = writeAuditedSequence(ctx, tr, changes, key, target, change)

			return writeErr
		},
	)

	return stored, changed, err
}
