package foundationdb

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/telemetry"
)

// Append commits one audit event in a separate transaction under a
// versionstamped key.
//
// The relay reads events in commit order. Producers use this method to
// store events after broker failures. Callers that require atomic mutation
// evidence must append inside their mutation transaction.
//
//   - One committed event receives a versionstamp.
func (s *OpsOutboxStore) Append(ctx context.Context, event json.RawMessage) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.ops_outbox.append")(&operationErr)
	operationErr = s.append(ctx, event)

	return operationErr
}

// AppendBatch writes events to the outbox through one OutboxWriter in one
// transaction in slice order.
//
// All events share one commit version and have increasing user versions.
// AppendBatch returns after the transaction commits.
//
//   - Two events share a transaction version.
func (s *OpsOutboxStore) AppendBatch(ctx context.Context, events []json.RawMessage) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.ops_outbox.append_batch")(&operationErr)
	operationErr = s.appendBatch(ctx, events)

	return operationErr
}

func (s *OpsOutboxStore) append(ctx context.Context, event json.RawMessage) error {
	if len(event) == 0 {
		err := errOpsOutboxAppendEmptyEvent
		slog.ErrorContext(ctx, "ops_outbox.append_empty", slog.String("err", err.Error()))

		return err
	}

	key, packErr := marshalOpsOutboxVersionstampedKey()
	if packErr != nil {
		slog.ErrorContext(ctx, "ops_outbox.append_pack_failed", slog.String("err", packErr.Error()))

		return fmt.Errorf("ops outbox append key: %w", packErr)
	}

	return commitOutboxEntries(
		ctx,
		s.db,
		func(tr fdb.Transaction) error {
			tr.SetVersionstampedKey(key, event)

			return nil
		},
	)
}

func (s *OpsOutboxStore) appendBatch(ctx context.Context, events []json.RawMessage) error {
	if len(events) == 0 {
		err := errOutboxBatchAppendDidNotReceiveAnyEvents
		slog.ErrorContext(ctx, "ops_outbox.append_batch_empty", slog.String("err", err.Error()))

		return err
	}

	return commitOutboxEntries(
		ctx,
		s.db,
		func(tr fdb.Transaction) error {
			writer := NewOutboxWriter(tr)

			for _, event := range events {
				if err := writer.WriteEventJSON(ctx, event); err != nil {
					return err
				}
			}

			return nil
		},
	)
}
