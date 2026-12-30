package foundationdb

import (
	"context"
	"errors"
	"fmt"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
)

func runNodeReadTransaction(
	ctx context.Context,
	database fdb.Database,
	operation string,
	read func(fdb.Transaction) error,
) error {
	for {
		if err := ctx.Err(); err != nil {
			return nodeOperationFailure(ctx, operation, fmt.Errorf("check context: %w", err))
		}

		transaction, err := database.CreateTransaction()
		if err != nil {
			return nodeOperationFailure(ctx, operation, fmt.Errorf("create transaction: %w", err))
		}

		readErr := read(transaction)
		if readErr == nil {
			transaction.Cancel()

			return nil
		}

		var databaseErr fdb.Error
		if !errors.As(readErr, &databaseErr) {
			transaction.Cancel()

			return nodeOperationFailure(ctx, operation, readErr)
		}

		if retryErr := transaction.OnError(databaseErr).Get(); retryErr != nil {
			transaction.Cancel()

			return nodeOperationFailure(
				ctx,
				operation,
				fmt.Errorf("retry transaction: %w", retryErr),
			)
		}

		transaction.Cancel()
	}
}

// readWithRetries uses one transaction for every attempt. The database
// timeout bounds the entire operation. Like the binding, this function
// retains the original error when OnError returns the original code.
func readWithRetries(
	ctx context.Context,
	database fdb.Database,
	read func(fdb.Transaction) error,
) error {
	transaction, err := database.CreateTransaction()
	if err != nil {
		return nodeOperationFailure(ctx, "create read transaction", err)
	}
	defer transaction.Cancel()

	for {
		attemptErr := read(transaction)
		var failure fdb.Error
		if !errors.As(attemptErr, &failure) {
			return attemptErr
		}

		if retryErr := transaction.OnError(failure).Get(); retryErr != nil {
			var terminal fdb.Error
			if errors.As(retryErr, &terminal) && terminal.Code == failure.Code {
				return attemptErr
			}

			return nodeOperationFailure(ctx, "retry read transaction", retryErr)
		}
	}
}
