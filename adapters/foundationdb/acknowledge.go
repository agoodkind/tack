package foundationdb

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/telemetry"
)

// ClearThrough deletes every outbox entry up to and including mark.
//
// The relay calls it only after the broker has acknowledged those events,
// so deletion is what marks them delivered; no separate high-water-mark key
// exists to drift out of step with the data.
//
//   - Clearing through A preserves the later entry B.
func (s *OpsOutboxStore) ClearThrough(ctx context.Context, mark []byte) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.ops_outbox.clear_through")(&operationErr)
	operationErr = s.clearThrough(ctx, mark)

	return operationErr
}

// checkOutboxMark rejects a mark that does not lie inside the outbox key
// family. Both callers use the mark to bound a range, and ClearThrough
// deletes that range, so an out-of-family mark is the difference between
// clearing delivered events and deleting product data.
func checkOutboxMark(ctx context.Context, mark []byte) error {
	if bytes.HasPrefix(mark, opsOutboxPrefix()) {
		return nil
	}

	err := errOpsOutboxMarkIsOutsideTheOutboxKeyFamily
	slog.ErrorContext(
		ctx,
		"ops_outbox.mark_out_of_family",
		slog.Int("mark_len", len(mark)),
		slog.String("err", err.Error()),
	)

	return err
}

func (s *OpsOutboxStore) clearThrough(ctx context.Context, mark []byte) error {
	if len(mark) == 0 {
		return nil
	}

	// A mark that is not an outbox key would make the cleared range run past
	// the outbox and destroy unrelated key families. The relay's mark comes
	// from a previous read, so a bad one means corrupted state, and refusing
	// costs one undelivered batch while proceeding costs other people's data.
	if err := checkOutboxMark(ctx, mark); err != nil {
		return err
	}

	// Strinc gives the first key after mark, which makes the exclusive end of
	// the cleared range include mark itself.
	end, endErr := fdb.Strinc(mark)
	if endErr != nil {
		slog.ErrorContext(ctx, "ops_outbox.clear_end_failed", slog.String("err", endErr.Error()))

		return fmt.Errorf("ops outbox clear end key: %w", endErr)
	}

	clearRange := fdb.KeyRange{Begin: fdb.Key(opsOutboxPrefix()), End: fdb.Key(end)}

	// A mutation with no result cannot go through db.Transact here: that
	// binding's closure must return an empty interface, and the repo's
	// staticcheck rule refuses a new one. The retry loop below is what
	// db.Transact does internally, spelled out.
	transaction, transactionErr := s.db.CreateTransaction()
	if transactionErr != nil {
		slog.ErrorContext(
			ctx,
			"ops_outbox.clear_transaction_failed",
			slog.String("err", transactionErr.Error()),
		)

		return fmt.Errorf("create ops outbox clear transaction: %w", transactionErr)
	}
	defer transaction.Cancel()

	for {
		transaction.ClearRange(clearRange)
		commitErr := transaction.Commit().Get()
		if commitErr == nil {
			return nil
		}

		var fdbErr fdb.Error
		if !errors.As(commitErr, &fdbErr) {
			slog.ErrorContext(ctx, "ops_outbox.clear_failed", slog.String("err", commitErr.Error()))

			return fmt.Errorf("clear ops outbox through mark: %w", commitErr)
		}

		if retryErr := transaction.OnError(fdbErr).Get(); retryErr != nil {
			slog.ErrorContext(
				ctx,
				"ops_outbox.clear_retry_failed",
				slog.String("err", retryErr.Error()),
			)

			return fmt.Errorf("retry clear ops outbox through mark: %w", retryErr)
		}
	}
}
