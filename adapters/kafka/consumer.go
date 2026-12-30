package audit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	coreaudit "goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/telemetry"
)

// ConsumerConfig configures the audit-consumer connections and background work.
type ConsumerConfig struct {
	Brokers         []string
	Topic           string
	GroupID         string
	BatchSize       int
	PollInterval    time.Duration
	SigningKeyPath  string
	NotarizerPeriod time.Duration
	// SigningHost records the claimed host on each notarization (TACK-437).
	SigningHost string

	// LagWarnMessages sets the per-partition warning threshold. Zero uses 1000.
	LagWarnMessages int64

	// SummaryEvery sets the record count between debug summaries. Zero uses 100.
	SummaryEvery int

	// TopicRetention limits how long the broker retains audit records during
	// consumer outages. Startup applies it to the topic. Zero uses one year.
	// Retention must cover recovery time to avoid losing pending events (TACK-336).
	TopicRetention time.Duration
}

// defaultTopicRetention bounds topic storage during consumer outages.
const defaultTopicRetention = 365 * 24 * time.Hour

// Consumer records Kafka audit events in TiDB and runs the embedded
// notarizer. It writes audit.events and audit.chain_heads.
type Consumer struct {
	cfg     ConsumerConfig
	kclient *kgo.Client
	store   coreaudit.DeliveryStore

	notarizer coreaudit.NotarizerLifecycle

	stop    chan struct{}
	stopped chan struct{}
	once    sync.Once

	summary processedSummary
	// consecutiveFailures counts consecutive polls with failed batches.
	// Only the loop reads or writes it.
	consecutiveFailures int
}

// WithDefaults fills unset consumer settings before the store selects a group.
//
// The store and broker must use one group ID.
//
// Example:
//
//	ConsumerConfig{GroupID: "tack-audit-projector"}
func (cfg ConsumerConfig) WithDefaults() ConsumerConfig {
	if cfg.Topic == "" {
		cfg.Topic = "audit.events.v1"
	}

	if cfg.GroupID == "" {
		cfg.GroupID = "tack-audit-projector"
	}

	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 256
	}

	if cfg.PollInterval <= 0 {
		const defaultPollInterval = 250 * time.Millisecond
		cfg.PollInterval = defaultPollInterval
	}

	if cfg.NotarizerPeriod <= 0 {
		cfg.NotarizerPeriod = time.Minute
	}

	if cfg.LagWarnMessages <= 0 {
		cfg.LagWarnMessages = 1000
	}

	if cfg.SummaryEvery <= 0 {
		cfg.SummaryEvery = 100
	}

	if cfg.TopicRetention <= 0 {
		cfg.TopicRetention = defaultTopicRetention
	}

	return cfg
}

// Start runs the poll loop and embedded notarizer until ctx ends or Close runs.
//
// A panic in the loop produces this log message.
//
//	"audit.consumer.loop_panic"
func (c *Consumer) Start(ctx context.Context) {
	if c.notarizer != nil {
		c.notarizer.Start(ctx)
	}

	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.ErrorContext(
					ctx,
					"audit.consumer.loop_panic",
					slog.Any("panic", r),
					slog.String("err", fmt.Sprintf("%v", r)),
				)
			}
		}()
		c.loop(ctx)
	}()
}

// Close stops the loop, finishes active work, and releases resources.
//
// Repeated calls do not repeat the stop signal.
//
//	nil
func (c *Consumer) Close() error {
	c.once.Do(func() { close(c.stop) })
	<-c.stopped
	if c.notarizer != nil {
		_ = c.notarizer.Close()
	}

	c.closeResources()

	return nil
}

func (c *Consumer) closeResources() {
	if c.kclient != nil {
		c.kclient.Close()
	}
}

func (c *Consumer) loop(ctx context.Context) {
	defer close(c.stopped)

	for {
		select {
		case <-c.stop:
			return
		case <-ctx.Done():
			return
		default:
		}

		pollStart := monoStart()
		fetchCtx, cancel := context.WithTimeout(ctx, c.cfg.PollInterval+5*time.Second)
		fetches := c.kclient.PollRecords(fetchCtx, c.cfg.BatchSize)
		cancel()

		if errs := fetches.Errors(); len(errs) > 0 {
			for _, fetchError := range errs {
				// An idle poll can end with a synthetic context error from
				// franz-go. Ignore cancellation and deadline errors here;
				// continue logging genuine partition errors.
				if errors.Is(fetchError.Err, context.DeadlineExceeded) ||
					errors.Is(fetchError.Err, context.Canceled) {
					continue
				}

				slog.ErrorContext(
					ctx,
					"audit.consumer.fetch_err",
					slog.String("topic", fetchError.Topic),
					slog.Int("partition", int(fetchError.Partition)),
					slog.String("err", fetchError.Err.Error()),
				)
			}
		}

		c.observeLag(ctx, fetches)

		hasRecords := fetches.NumRecords() > 0
		failed := false
		if hasRecords {
			failed = c.projectFetches(ctx, fetches)
		}

		if !hasRecords {
			continue
		}

		telemetry.ObserveAuditConsumerBatchLatency(sinceMs(pollStart))
		c.backOffAfterFailures(ctx, failed)
	}
}
