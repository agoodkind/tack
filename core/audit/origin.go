package audit

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
)

// DeadLetterKey identifies a dead-letter row by its original Kafka position.
type DeadLetterKey struct {
	Topic     string
	Partition int32
	Offset    int64
}

// String encodes the key for the replay header.
//
// The topic precedes the partition and offset.
//
//	"audit.events.v1/3/42"
func (k DeadLetterKey) String() string {
	return k.Topic + "/" + strconv.FormatInt(int64(k.Partition), 10) + "/" + strconv.FormatInt(
		k.Offset,
		10,
	)
}

// noDeadLetter is the zero key when a record does not identify a dead-letter
// row.
var noDeadLetter = DeadLetterKey{Topic: "", Partition: 0, Offset: 0}

// Payload normalizes nil tombstone values to empty bytes.
//
// SQL NULL would violate the dead-letter payload constraint and repeatedly
// fail the batch.
//
//	[]byte{}
func (rec DeliveryRecord) Payload() []byte {
	if rec.Value == nil {
		return []byte{}
	}

	return rec.Value
}

// ParseDeadLetterKey decodes a replay header and logs invalid values once
// with the replay record's offset.
//
// The header identifies the original topic, partition and offset.
//
//	"audit.events.v1/3/42"
func ParseDeadLetterKey(ctx context.Context, value string, offset int64) (DeadLetterKey, error) {
	parts := strings.Split(value, "/")
	const componentCount = 3
	if len(parts) != componentCount {
		err := validationError(
			fmt.Sprintf("dead-letter key %q: want topic/partition/offset", value),
		)
		slog.WarnContext(
			ctx,
			"audit.consumer.dlq_replay_header_ignored",
			slog.Int64("offset", offset),
			slog.String("err", err.Error()),
		)

		return noDeadLetter, err
	}

	partition, err := strconv.ParseInt(parts[1], 10, 32)
	if err != nil {
		slog.WarnContext(
			ctx,
			"audit.consumer.dlq_replay_header_ignored",
			slog.Int64("offset", offset),
			slog.String("err", err.Error()),
		)

		return noDeadLetter, fmt.Errorf("dead-letter key %q: partition: %w", value, err)
	}

	position, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		slog.WarnContext(
			ctx,
			"audit.consumer.dlq_replay_header_ignored",
			slog.Int64("offset", offset),
			slog.String("err", err.Error()),
		)

		return noDeadLetter, fmt.Errorf("dead-letter key %q: offset: %w", value, err)
	}

	return DeadLetterKey{Topic: parts[0], Partition: int32(partition), Offset: position}, nil
}
