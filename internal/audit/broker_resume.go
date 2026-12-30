package audit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"

	"github.com/twmb/franz-go/pkg/kgo"
	coreaudit "goodkind.io/tack/core/audit"
)

var errTiDBBrokersRequired = errors.New("TiDB audit consumer requires Kafka brokers")

// NewTiDBConsumer resumes the Kafka projector from TiDB checkpoints.
//
// The consumer uses the committed database position for each assigned Kafka
// partition. The caller retains the TiDB pool.
//
// For example, after restoring a database backup:
//   - If TiDB records offset 42 for partition 3, consumption starts at 42 even
//     when Kafka records the consumer group's offset as 100.
//   - If TiDB lacks a checkpoint for partition 3, consumption starts at zero.
func NewTiDBConsumer(ctx context.Context, cfg ConsumerConfig, pool *sql.DB) (*Consumer, error) {
	cfg = applyConsumerDefaults(cfg)
	if len(cfg.Brokers) == 0 {
		return nil, errTiDBBrokersRequired
	}

	if err := pool.PingContext(ctx); err != nil {
		return nil, logAuditStorageFailure(ctx, fmt.Errorf("connect TiDB audit consumer: %w", err))
	}

	store := &tiDBDeliveryStore{pool: pool, group: cfg.GroupID}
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
		return nil, logAuditStorageFailure(
			ctx,
			fmt.Errorf("create TiDB audit Kafka client: %w", err),
		)
	}

	if err := ensureAuditTopic(ctx, client, cfg.Topic, cfg.TopicRetention); err != nil {
		client.Close()

		return nil, err
	}

	consumer := &Consumer{
		cfg:       cfg,
		kclient:   client,
		store:     store,
		notarizer: nil,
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
	if cfg.SigningKeyPath != "" {
		notarizer, err := newTiDBNotarizer(pool, cfg)
		if err != nil {
			client.Close()

			return nil, err
		}

		consumer.notarizer = notarizer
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
					return nil, logAuditStorageFailure(
						ctx,
						fmt.Errorf("resume audit partition %s/%d: %w", topic, partition, err),
					)
				}

				partitions[partition] = kgo.NoResetOffset().At(next)
			}
		}

		return offsets, nil
	}
}

type tiDBDeliveryStore struct {
	pool  *sql.DB
	group string
}

func (store *tiDBDeliveryStore) NextOffset(
	ctx context.Context,
	partition coreaudit.TopicPartition,
) (int64, error) {
	var next int64
	err := store.pool.QueryRowContext(
		ctx,
		"SELECT `offset` FROM audit.consumer_offsets WHERE consumer_group = ? AND topic = ? AND `partition` = ?",
		store.group,
		partition.Topic,
		partition.Partition,
	).Scan(
		&next,
	)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, logAuditStorageFailure(
			ctx,
			fmt.Errorf(
				"load audit offset for %s/%d: %w",
				partition.Topic,
				partition.Partition,
				err,
			),
		)
	}

	return next, nil
}
