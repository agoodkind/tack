package auditconsumer

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"strings"

	audit "goodkind.io/tack/adapters/kafka"
	"goodkind.io/tack/audit-consumer/auditrelay"
	"goodkind.io/tack/core/config"
)

func newAuditRelay(
	ctx context.Context,
	cfg config.AuditConsumerSettings,
	pool *sql.DB,
) (auditrelay.Opened, error) {
	relayConfig := auditrelay.Config{
		Brokers:               splitBrokers(cfg.Brokers),
		Topic:                 cfg.Topic,
		FDBClusterFile:        cfg.FDBClusterFile,
		FDBTransactionTimeout: cfg.FDBTransactionTimeout,
		PollInterval:          cfg.PollInterval,
		BatchSize:             cfg.BatchSize,
		LeaseDuration:         0,
		AfterProduce:          nil,
		AfterLeaseAcquired:    nil,
	}

	opened, err := auditrelay.OpenTiDB(ctx, relayConfig, pool)
	if err != nil {
		slog.ErrorContext(ctx, "audit_consumer.relay_open_failed", slog.String("err", err.Error()))

		return opened, fmt.Errorf("open the audit relay: %w", err)
	}

	return opened, nil
}

func newAuditConsumer(
	ctx context.Context,
	cfg config.AuditConsumerSettings,
	pool *sql.DB,
) (*audit.Consumer, error) {
	signingHost := cfg.SigningHost
	if signingHost == "" {
		hostname, err := os.Hostname()
		if err != nil {
			slog.ErrorContext(
				ctx,
				"audit_consumer.hostname_failed",
				slog.String("err", err.Error()),
			)

			return nil, fmt.Errorf("read the hostname for the signing host: %w", err)
		}

		signingHost = hostname
	}

	consumerConfig := audit.ConsumerConfig{
		Brokers:         splitBrokers(cfg.Brokers),
		Topic:           cfg.Topic,
		GroupID:         cfg.GroupID,
		BatchSize:       cfg.BatchSize,
		PollInterval:    cfg.PollInterval,
		SigningKeyPath:  cfg.SigningKeyPath,
		NotarizerPeriod: cfg.NotarizerPeriod,
		SigningHost:     signingHost,
		LagWarnMessages: cfg.LagWarnMessages,
		SummaryEvery:    cfg.SummaryEvery,
		TopicRetention:  cfg.TopicRetention,
	}

	consumer, err := NewTiDBConsumer(ctx, consumerConfig, pool)
	if err != nil {
		slog.ErrorContext(ctx, "audit_consumer.consumer_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("new consumer: %w", err)
	}

	return consumer, nil
}

func splitBrokers(raw string) []string {
	parts := strings.Split(raw, ",")

	out := parts[:0]
	for _, p := range parts {
		s := strings.TrimSpace(p)
		if s == "" {
			continue
		}

		out = append(out, s)
	}

	return out
}
