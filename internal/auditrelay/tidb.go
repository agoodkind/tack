package auditrelay

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"goodkind.io/tack/core/audit"
	auditadapter "goodkind.io/tack/internal/audit"
)

// OpenTiDB builds the relay with TiDB and FoundationDB outboxes.
//
// OpenTiDB uses pool for the publisher. The caller closes the pool.
//
// For example, the FoundationDB cluster setting selects the event sources:
//   - With FDBClusterFile empty, the relay reads only TiDB pending events.
//   - With FDBClusterFile set to a valid cluster file, the relay also reads the
//     FoundationDB outbox after acquiring its lease.
func OpenTiDB(ctx context.Context, cfg Config, pool *sql.DB) (Opened, error) {
	var outbox audit.FoundationDBOutbox
	if cfg.FDBClusterFile != "" {
		var err error
		outbox, err = openFoundationDBOutbox(cfg)
		if err != nil {
			return Opened{}, err
		}
	}

	recorder, err := newRelayRecorder(cfg)
	if err != nil {
		return Opened{}, err
	}

	relay, err := auditadapter.NewTiDBRelay(
		ctx,
		audit.RelayConfig{
			Recorder:           recorder,
			FoundationDB:       outbox,
			PollInterval:       cfg.PollInterval,
			BatchSize:          cfg.BatchSize,
			AfterProduce:       cfg.AfterProduce,
			AfterLeaseAcquired: cfg.AfterLeaseAcquired,
		},
		pool,
	)
	if err != nil {
		slog.ErrorContext(ctx, "audit.relay_tidb_open_failed", slog.Any("err", err))

		return Opened{}, errors.Join(
			fmt.Errorf("open TiDB relay: %w", err),
			recorder.CloseContext(ctx),
		)
	}

	return Opened{Relay: relay, Recorder: recorder}, nil
}
