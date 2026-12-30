package foundationdb

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/telemetry"
)

// SeedSequenceByKey raises counterKey to value without lowering it.
//
// When the counter changes, the transaction also writes one change event
// with the old and new counter values. It refuses to change the counter
// when ctx lacks a mutation operation.
//
//   - A seed of 7 leaves a counter at 9 unchanged.
func (s *NodeStore) SeedSequenceByKey(
	ctx context.Context,
	orgID uuid.UUID,
	counterKey string,
	value int64,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.seed_sequence_by_key")(&operationErr)
	operationErr = s.seedSequenceByKey(ctx, orgID, counterKey, value)

	return operationErr
}

// PeekSequenceByKey reads counterKey without changing it.
//
// The caller can inspect the counter without allocating a number.
//
//   - A counter at 9 returns 9 and stays at 9.
func (s *NodeStore) PeekSequenceByKey(
	ctx context.Context,
	orgID uuid.UUID,
	counterKey string,
) (int64, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.peek_sequence_by_key")(&operationErr)
	value, operationErr := s.peekSequenceByKey(ctx, orgID, counterKey)

	return value, operationErr
}

func (s *NodeStore) seedSequenceByKey(
	ctx context.Context,
	orgID uuid.UUID,
	counterKey string,
	value int64,
) error {
	var err error
	_, _, err = s.writeSequenceWithAudit(
		ctx,
		orgID,
		"node.seed_sequence_by_key",
		fdb.Key(sequenceByKeyKey(orgID, counterKey)),
		keySequenceTarget(orgID, counterKey),
		raiseSequence(value),
	)
	if err != nil {
		if searchFailureWasLogged(err) {
			return err
		}

		wrapped := fmt.Errorf("fdb seed sequence for %q: %w", counterKey, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.seed_sequence_by_key_failed",
			slog.String("counter_key", counterKey),
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	return nil
}

func (s *NodeStore) peekSequenceByKey(
	ctx context.Context,
	orgID uuid.UUID,
	counterKey string,
) (int64, error) {
	var err error
	var raw []byte
	err = runNodeReadTransaction(
		ctx,
		s.db,
		"node.peek_sequence_by_key",
		func(tr fdb.Transaction) error {
			var readErr error
			raw, readErr = tr.Get(fdb.Key(sequenceByKeyKey(orgID, counterKey))).Get()
			if readErr != nil {
				wrapped := fmt.Errorf("read sequence for %q: %w", counterKey, readErr)
				telemetry.L(ctx).ErrorContext(
					ctx,
					"node.sequence.read_failed",
					slog.String("err", wrapped.Error()),
					slog.String("counter_key", counterKey),
				)

				return loggedSearchError{err: wrapped}
			}

			return nil
		},
	)
	if err != nil {
		if searchFailureWasLogged(err) {
			return 0, err
		}

		wrapped := fmt.Errorf("read sequence for %q: %w", counterKey, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.peek_sequence_failed",
			slog.String("err", wrapped.Error()),
			slog.String("counter_key", counterKey),
		)

		return 0, wrapped
	}

	decoded, decodeErr := readEncodedSequence(raw)
	if decodeErr != nil {
		wrapped := fmt.Errorf("decode sequence for %q: %w", counterKey, decodeErr)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.peek_sequence_decode_failed",
			slog.String("err", wrapped.Error()),
			slog.String("counter_key", counterKey),
		)

		return 0, wrapped
	}

	return decoded, nil
}
