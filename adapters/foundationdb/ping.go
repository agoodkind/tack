package foundationdb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/telemetry"
)

// Ping fetches a read version to verify the FoundationDB client can serve a
// read.
//
// A context deadline bounds each FDB retry.
//
//   - A successful read version check returns nil.
func (s *Stores) Ping(ctx context.Context) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.ping")(&operationErr)
	operationErr = s.ping(ctx)

	return operationErr
}

func fdbPingError(ctx context.Context, err error) error {
	slog.ErrorContext(ctx, "foundationdb.ping_failed", slog.String("err", err.Error()))

	return fmt.Errorf("foundationdb ping: %w", err)
}

func (s *Stores) ping(ctx context.Context) error {
	if contextErr := ctx.Err(); contextErr != nil {
		return fdbPingError(ctx, contextErr)
	}

	transaction, transactionErr := s.db.CreateTransaction()
	if transactionErr != nil {
		return fdbPingError(ctx, transactionErr)
	}
	defer transaction.Cancel()

	deadline, hasDeadline := ctx.Deadline()
	if hasDeadline {
		timeoutMilliseconds := deadline.Sub(clock.Now()).Milliseconds()
		if timeoutMilliseconds <= 0 {
			return fdbPingError(ctx, context.DeadlineExceeded)
		}

		if timeoutErr := transaction.Options().SetTimeout(timeoutMilliseconds); timeoutErr != nil {
			return fdbPingError(ctx, timeoutErr)
		}
	}

	for {
		_, readErr := transaction.GetReadVersion().Get()
		if readErr == nil {
			return nil
		}

		if contextErr := ctx.Err(); contextErr != nil {
			return fdbPingError(ctx, contextErr)
		}

		var fdbErr fdb.Error
		if !errors.As(readErr, &fdbErr) {
			return fdbPingError(ctx, readErr)
		}

		if retryErr := transaction.OnError(fdbErr).Get(); retryErr != nil {
			return fdbPingError(ctx, retryErr)
		}
	}
}
