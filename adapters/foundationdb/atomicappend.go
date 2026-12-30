package foundationdb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/clock"
)

// commitOutboxEntries runs apply in a transaction and commits it. It retries
// retryable FoundationDB errors and runs apply again on each attempt. The
// context deadline sets the transaction timeout, and the end of the context
// cancels the transaction.
func commitOutboxEntries(
	ctx context.Context,
	database fdb.Database,
	apply func(fdb.Transaction) error,
) error {
	// This explicit retry loop avoids db.Transact's required empty-interface
	// return type, which repository static checks prohibit adding. OnError
	// resets the transaction before the loop reapplies mutations.
	transaction, transactionErr := database.CreateTransaction()
	if transactionErr != nil {
		slog.ErrorContext(
			ctx,
			"ops_outbox.append_transaction_failed",
			slog.String("err", transactionErr.Error()),
		)

		return fmt.Errorf("create ops outbox append transaction: %w", transactionErr)
	}
	defer transaction.Cancel()
	// The watcher cancels blocked Commit and OnError waits when ctx ends,
	// including contexts without deadlines. Cancel also permits repeated calls
	// from deferred cleanup after commit.
	watchDone := make(chan struct{})
	defer close(watchDone)
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				slog.ErrorContext(
					ctx,
					"ops_outbox.append_watch_panic",
					slog.Any("panic", recovered),
					slog.String("err", fmt.Sprintf("%v", recovered)),
				)
			}
		}()
		select {
		case <-ctx.Done():
			transaction.Cancel()
		case <-watchDone:
		}
	}()
	// Match the transaction timeout to the caller's remaining deadline.
	// The watcher also stops retry backoff when the context ends.
	if deadline, hasDeadline := ctx.Deadline(); hasDeadline {
		budget := max(deadline.Sub(clock.Now()).Milliseconds(), 1)
		if optionErr := transaction.Options().SetTimeout(budget); optionErr != nil {
			// Reject setup failures rather than using FoundationDB's default
			// timeout in place of the caller's deadline.
			slog.ErrorContext(
				ctx,
				"ops_outbox.append_timeout_option_failed",
				slog.Int64("budget_ms", budget),
				slog.String("err", optionErr.Error()),
			)

			return fmt.Errorf("set ops outbox append timeout %dms: %w", budget, optionErr)
		}
	}

	for {
		if applyErr := apply(transaction); applyErr != nil {
			slog.ErrorContext(
				ctx,
				"ops_outbox.append_apply_failed",
				slog.String("err", applyErr.Error()),
			)

			return fmt.Errorf("prepare ops outbox entries: %w", applyErr)
		}

		commitErr := transaction.Commit().Get()
		if commitErr == nil {
			return nil
		}

		var fdbErr fdb.Error
		if !errors.As(commitErr, &fdbErr) {
			slog.ErrorContext(
				ctx,
				"ops_outbox.append_failed",
				slog.String("err", commitErr.Error()),
			)

			return fmt.Errorf("append ops outbox event: %w", commitErr)
		}

		if ctxErr := ctx.Err(); ctxErr != nil {
			slog.ErrorContext(
				ctx,
				"ops_outbox.append_abandoned",
				slog.String("commit_err", commitErr.Error()),
				slog.String("err", ctxErr.Error()),
			)

			return fmt.Errorf("append ops outbox event: %w", errors.Join(ctxErr, commitErr))
		}

		if retryErr := transaction.OnError(fdbErr).Get(); retryErr != nil {
			slog.ErrorContext(
				ctx,
				"ops_outbox.append_retry_failed",
				slog.String("err", retryErr.Error()),
			)

			return fmt.Errorf("retry append ops outbox event: %w", retryErr)
		}
	}
}
