package audit

import (
	"context"
	"time"
)

// TopicPartition identifies one ordered stream of audit records.
type TopicPartition struct {
	Topic     string
	Partition int32
}

// DeliveryRecord includes the position, payload and replay origin.
type DeliveryRecord struct {
	TopicPartition

	Offset       int64
	Value        []byte
	ReplayOrigin *DeadLetterKey
}

// DeliveryStore commits ledger changes and the next offset together.
type DeliveryStore interface {
	NextOffset(ctx context.Context, partition TopicPartition) (int64, error)
	ProjectBatch(ctx context.Context, partition TopicPartition, records []DeliveryRecord) error
}

// NotarizerLifecycle controls periodic signing of ledger checkpoints.
type NotarizerLifecycle interface {
	Start(ctx context.Context)
	Close() error
}

// ConsumerOffset is one committed row of audit.consumer_offsets. Offset is
// the offset of the next record the consumer will project.
type ConsumerOffset struct {
	Group     string
	Topic     string
	Partition int32
	Offset    int64
	UpdatedAt time.Time
}
