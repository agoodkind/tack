package integration_test

import (
	"context"
	"database/sql"

	tidbaudit "goodkind.io/tack/adapters/tidb/audit"
	"goodkind.io/tack/core/audit"
)

// cancellationOutbox cancels the command context immediately after the outbox
// durably records read admission.
type cancellationOutbox struct {
	inner  audit.OutboxWriter
	cancel context.CancelFunc
}

func (observer cancellationOutbox) WriteOutbox(ctx context.Context, event audit.Event) error {
	err := observer.inner.WriteOutbox(ctx, event)
	if err == nil {
		observer.cancel()
	}

	return err
}

func cancellationReadOutbox(pool *sql.DB, cancel context.CancelFunc) audit.OutboxWriter {
	return cancellationOutbox{
		inner:  tidbaudit.NewTiDBOutbox(pool),
		cancel: cancel,
	}
}
