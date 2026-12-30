// Package audit publishes and consumes audit records in Kafka.
package audit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/twmb/franz-go/pkg/kgo"
	coreaudit "goodkind.io/tack/core/audit"
)

var errBrokersRequired = errors.New("audit consumer requires Kafka brokers")

// NewConsumer resumes each Kafka partition from the delivery store.
//
// The consumer starts the optional notarizer when consumption starts.
//
// Example:
//
//	ConsumerConfig{Topic: "audit.events.v1", GroupID: "tack-audit-projector"}
func NewConsumer(
	ctx context.Context,
	cfg ConsumerConfig,
	store coreaudit.DeliveryStore,
	notarizer coreaudit.NotarizerLifecycle,
) (*Consumer, error) {
	cfg = cfg.WithDefaults()
	if len(cfg.Brokers) == 0 {
		return nil, errBrokersRequired
	}

	client, err := kgo.NewClient(
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.ConsumerGroup(cfg.GroupID),
		kgo.ConsumeTopics(cfg.Topic),
		kgo.DisableAutoCommit(),
		kgo.ConsumeResetOffset(kgo.NoResetOffset()),
		kgo.AdjustFetchOffsetsFn(assignedDeliveryOffsets(store)),
		kgo.FetchMaxWait(cfg.PollInterval),
	)
	if err != nil {
		slog.ErrorContext(ctx, "audit.kafka.client_failed", slog.Any("err", err))

		return nil, fmt.Errorf("create audit Kafka client: %w", err)
	}

	if err := ensureAuditTopic(ctx, client, cfg.Topic, cfg.TopicRetention); err != nil {
		client.Close()

		return nil, err
	}

	consumer := &Consumer{
		cfg:       cfg,
		kclient:   client,
		store:     store,
		notarizer: notarizer,
		stop:      make(chan struct{}),
		stopped:   make(chan struct{}),
		once:      sync.Once{},
		summary: processedSummary{
			count:        0,
			verbCounts:   make(map[string]int),
			commitOffset: 0,
		},
		consecutiveFailures: 0,
	}

	return consumer, nil
}

type assignedOffsets = map[string]map[int32]kgo.Offset

func assignedDeliveryOffsets(
	store coreaudit.DeliveryStore,
) func(context.Context, assignedOffsets) (assignedOffsets, error) {
	return func(ctx context.Context, offsets assignedOffsets) (assignedOffsets, error) {
		for topic, partitions := range offsets {
			for partition := range partitions {
				next, err := store.NextOffset(
					ctx,
					coreaudit.TopicPartition{Topic: topic, Partition: partition},
				)
				if err != nil {
					slog.ErrorContext(
						ctx,
						"audit.resume_failed",
						slog.String("topic", topic),
						slog.Int("partition", int(partition)),
						slog.String("err", fmt.Sprintf("%T", err)),
					)

					return nil, fmt.Errorf(
						"resume audit partition %s/%d: %w",
						topic,
						partition,
						err,
					)
				}

				partitions[partition] = kgo.NoResetOffset().At(next)
			}
		}

		return offsets, nil
	}
}
