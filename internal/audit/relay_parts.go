package audit

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/twmb/franz-go/pkg/kgo"
	"goodkind.io/tack/core/telemetry"
)

// ProduceMessage publishes one encoded record and waits for Kafka.
//
// Kafka uses the supplied key to select the partition.
//
// Example:
//
//	{"verb":"node.read"}
func (k *KafkaRecorder) ProduceMessage(ctx context.Context, key, value []byte) error {
	produceCtx, cancel := context.WithTimeout(ctx, k.produceTimeout)
	defer cancel()
	telemetry.IncAuditKafkaProduceInflight()
	result := k.client.ProduceSync(produceCtx, &kgo.Record{Topic: k.topic, Key: key, Value: value})
	telemetry.DecAuditKafkaProduceInflight()
	if err := result.FirstErr(); err != nil {
		telemetry.IncAuditKafkaProduce("error")
		slog.ErrorContext(
			ctx,
			"audit.kafka.message_produce_failed",
			slog.String("topic", k.topic),
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("publish audit transport message to Kafka: %w", err)
	}

	telemetry.IncAuditKafkaProduce("ok")

	return nil
}
