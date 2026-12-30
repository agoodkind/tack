package audit

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"

	coreaudit "goodkind.io/tack/core/audit"
)

type tiDBRelayOutbox struct {
	pool *sql.DB
}

// NewTiDBRelay creates an audit relay that uses TiDB for pending events.
//
// The caller retains the publisher pool. The relay also reads the configured
// FoundationDB outbox.
//
// For example, when Start processes pending events A and B in one group:
//   - If Kafka acknowledges A and rejects B, the relay deletes A and leaves B
//     pending when the database transaction commits.
//   - If that commit fails, both events remain pending and a later attempt can
//     publish A again.
func NewTiDBRelay(
	ctx context.Context,
	cfg coreaudit.RelayConfig,
	pool *sql.DB,
) (*coreaudit.Relay, error) {
	if err := pool.PingContext(ctx); err != nil {
		return nil, logAuditStorageFailure(ctx, fmt.Errorf("connect TiDB audit publisher: %w", err))
	}

	var start [1]byte
	_, _ = rand.Read(start[:])

	relay, err := coreaudit.NewRelay(cfg, &tiDBRelayOutbox{pool: pool}, int16(start[0]))
	if err != nil {
		return nil, logAuditStorageFailure(ctx, fmt.Errorf("configure TiDB relay: %w", err))
	}

	return relay, nil
}
