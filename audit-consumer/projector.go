package auditconsumer

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"

	audit "goodkind.io/tack/adapters/kafka"
	tidbaudit "goodkind.io/tack/adapters/tidb/audit"
	coreaudit "goodkind.io/tack/core/audit"
)

// NewTiDBConsumer resumes the Kafka projector from TiDB checkpoints.
//
// The caller owns the pool. The consumer uses the committed database
// position for each partition even when Kafka reports a later offset.
//
// Example:
//
//	audit.ConsumerConfig{GroupID: "tack-audit-projector"}
func NewTiDBConsumer(
	ctx context.Context,
	cfg audit.ConsumerConfig,
	pool *sql.DB,
) (*audit.Consumer, error) {
	cfg = cfg.WithDefaults()
	store, err := tidbaudit.NewDeliveryStore(ctx, pool, cfg.GroupID)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit_consumer.store_failed",
			slog.String("group", cfg.GroupID),
			slog.String("err", fmt.Sprintf("%T", err)),
		)

		return nil, fmt.Errorf("open audit delivery store: %w", err)
	}

	var notarizer coreaudit.NotarizerLifecycle
	if cfg.SigningKeyPath != "" {
		notarizer, err = tidbaudit.NewTiDBNotarizer(
			pool,
			tidbaudit.NotarizerConfig{
				SigningKeyPath: cfg.SigningKeyPath,
				SigningHost:    cfg.SigningHost,
				Period:         cfg.NotarizerPeriod,
			},
		)
		if err != nil {
			slog.ErrorContext(
				ctx,
				"audit_consumer.notarizer_failed",
				slog.String("group", cfg.GroupID),
				slog.String("err", fmt.Sprintf("%T", err)),
			)

			return nil, fmt.Errorf("configure audit notarizer: %w", err)
		}
	}

	consumer, err := audit.NewConsumer(ctx, cfg, store, notarizer)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit_consumer.kafka_failed",
			slog.String("group", cfg.GroupID),
			slog.String("err", fmt.Sprintf("%T", err)),
		)

		return nil, fmt.Errorf("open audit consumer: %w", err)
	}

	return consumer, nil
}
