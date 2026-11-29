package auditconsumer

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/auditrelay"
	"goodkind.io/tack/internal/config"
)

func newAuditRelay(
	ctx context.Context,
	cfg config.AuditConsumerSettings,
	pool *sql.DB,
) (auditrelay.Opened, error) {
	relayConfig := auditrelay.Config{
		Brokers:               splitBrokers(cfg.Brokers),
		Topic:                 cfg.Topic,
		YugabyteDSN:           cfg.YugabyteDSN,
		FDBClusterFile:        cfg.FDBClusterFile,
		FDBTransactionTimeout: cfg.FDBTransactionTimeout,
		PollInterval:          cfg.PollInterval,
		BatchSize:             cfg.BatchSize,
		LeaseDuration:         0,
		AfterProduce:          nil,
		AfterLeaseAcquired:    nil,
	}
	var opened auditrelay.Opened
	var err error
	if cfg.SQLBackend == config.SQLBackendTiDB {
		opened, err = auditrelay.OpenTiDB(ctx, relayConfig, pool)
	} else {
		opened, err = auditrelay.Open(ctx, relayConfig)
	}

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
		YugabyteDSN:     cfg.YugabyteDSN,
		SigningKeyPath:  cfg.SigningKeyPath,
		NotarizerPeriod: cfg.NotarizerPeriod,
		SigningHost:     signingHost,
		LagWarnMessages: cfg.LagWarnMessages,
		SummaryEvery:    cfg.SummaryEvery,
		PartitionPeriod: cfg.PartitionPeriod,
		TopicRetention:  cfg.TopicRetention,
	}
	var consumer *audit.Consumer
	var err error
	if cfg.SQLBackend == config.SQLBackendTiDB {
		consumer, err = audit.NewTiDBConsumer(ctx, consumerConfig, pool)
	} else {
		consumer, err = audit.NewConsumer(ctx, consumerConfig)
	}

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
