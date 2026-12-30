package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
)

// MessageProducer publishes an encoded audit message with its partition key.
type MessageProducer interface {
	ProduceMessage(ctx context.Context, key []byte, value []byte) error
}

// RelayRecorder publishes both events and encoded messages.
type RelayRecorder interface {
	Recorder
	MessageProducer
}

// produceEntry produces one FoundationDB outbox entry as a plain event or transport message.
// It sets a missing manifest commit_version from the entry's versionstamp
// and preserves part messages unchanged.
func (r *Relay) produceEntry(ctx context.Context, entry RelayOutboxEntry) (uuid.UUID, error) {
	message, isTransport, err := DecodeTransportMessage(entry.Event)
	if err != nil {
		return uuid.Nil, err
	}

	if !isTransport {
		return r.produceEvent(ctx, entry)
	}

	value := []byte(entry.Event)
	if message.Message == messageKindManifest && message.CommitVersion == "" {
		message.CommitVersion = entry.CommitVersion
		if value, err = encodeTransportMessage(message); err != nil {
			return uuid.Nil, err
		}
	}

	return message.EventID, r.produceMessage(ctx, message.partitionKey(), value)
}

// produceEvent records a plain FoundationDB event through Recorder after
// setting a missing Context.CommitVersion from the entry's versionstamp.
func (r *Relay) produceEvent(ctx context.Context, entry RelayOutboxEntry) (uuid.UUID, error) {
	var event Event
	if err := json.Unmarshal(entry.Event, &event); err != nil {
		slog.ErrorContext(
			ctx,
			"audit.relay.foundationdb_decode_failed",
			slog.String("err", err.Error()),
		)

		return uuid.Nil, fmt.Errorf("decode FoundationDB outbox event: %w", err)
	}

	if event.Context.CommitVersion == "" {
		event.Context.CommitVersion = entry.CommitVersion
	}

	if err := r.recorder.Record(ctx, event); err != nil {
		slog.ErrorContext(
			ctx,
			"audit.relay.event_produce_failed",
			slog.String("event_id", event.EventID.String()),
			slog.String("err", err.Error()),
		)

		return uuid.Nil, fmt.Errorf("produce event %s: %w", event.EventID, err)
	}

	return event.EventID, nil
}

func (r *Relay) produceMessage(ctx context.Context, key, value []byte) error {
	if err := r.recorder.ProduceMessage(ctx, key, value); err != nil {
		slog.ErrorContext(
			ctx,
			"audit.relay.message_produce_failed",
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("publish audit transport message: %w", err)
	}

	return nil
}

// stopAfterProduce reports whether AfterProduce requested a stop.
// It logs the event ID and error when the function requests a stop.
func (r *Relay) stopAfterProduce(ctx context.Context, eventID uuid.UUID) bool {
	if r.afterProduce == nil {
		return false
	}

	if err := r.afterProduce(ctx, eventID); err != nil {
		slog.WarnContext(
			ctx,
			"audit.relay.stopped_after_produce",
			slog.String("event_id", eventID.String()),
			slog.String("err", err.Error()),
		)

		return true
	}

	return false
}

// partitionKey returns the organization ID bytes followed by the two shard bytes,
// using the same encoding as PartitionKey for plain events.
func (message transportMessage) partitionKey() []byte {
	key := make([]byte, 0, len(message.OrgID)+2)
	key = append(key, message.OrgID[:]...)

	return append(key, byte((message.Shard>>8)&0xFF), byte(message.Shard&0xFF))
}
