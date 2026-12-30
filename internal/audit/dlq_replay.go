package audit

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/twmb/franz-go/pkg/kgo"
	coreaudit "goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/telemetry"
)

// Replay republishes the original payload and dead-letter key.
//
// The consumer counts failed attempts even when it cannot decode the
// payload. Valid events use the original chain partition key.
//
// Example replay header value:
//
//	"audit.events.v1/3/42"
func (k *KafkaRecorder) Replay(ctx context.Context, letter coreaudit.DeadLetter) error {
	produceCtx, cancel := context.WithTimeout(ctx, k.produceTimeout)
	defer cancel()
	rec := &kgo.Record{
		Topic:   k.topic,
		Key:     coreaudit.ReplayPartitionKey(letter.Payload),
		Value:   letter.Payload,
		Headers: []kgo.RecordHeader{{Key: dlqReplayHeader, Value: []byte(letter.Key.String())}},
	}
	telemetry.IncAuditKafkaProduceInflight()
	start := monoStart()
	res := k.client.ProduceSync(produceCtx, rec)
	telemetry.DecAuditKafkaProduceInflight()
	telemetry.ObserveAuditKafkaProduceLatency(sinceMs(start))
	if err := res.FirstErr(); err != nil {
		telemetry.IncAuditKafkaProduce("error")
		slog.ErrorContext(
			ctx,
			"audit.dlq.replay_produce_failed",
			slog.String("dead_letter", letter.Key.String()),
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("replay dead letter %s: %w", letter.Key, err)
	}

	telemetry.IncAuditKafkaProduce("ok")
	slog.InfoContext(
		ctx,
		"audit.dlq.replayed",
		slog.String("dead_letter", letter.Key.String()),
		slog.Int("attempt_count", letter.AttemptCount),
		slog.Time("received_at", letter.ReceivedAt),
	)

	return nil
}
