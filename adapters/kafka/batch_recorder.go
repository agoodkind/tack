// batch_recorder.go defines batch recording for ledger backends. The buffered
// recorder flushes read-class events in one broker request (TACK-506).

package audit

import (
	"context"
	"log/slog"

	"github.com/twmb/franz-go/pkg/kgo"
	coreaudit "goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/telemetry"
)

// RecordBatch produces every event in one synchronous call and returns events
// the broker refused.
//
// It counts encoding failures as dropped and excludes
// those events because retrying cannot change their bytes.
//
// Example:
//
//	[]Event{{Verb: "node.read"}}
func (k *KafkaRecorder) RecordBatch(
	ctx context.Context,
	events []coreaudit.Event,
) ([]coreaudit.Event, error) {
	records := make([]*kgo.Record, 0, len(events))

	produced := make([]coreaudit.Event, 0, len(events))
	for _, event := range events {
		payload, err := coreaudit.MarshalEvent(event)
		if err != nil {
			telemetry.IncAuditDropped(event.Verb, "kafka_marshal")
			telemetry.IncAuditKafkaProduce("error")

			continue
		}

		records = append(
			records,
			&kgo.Record{Topic: k.topic, Key: coreaudit.PartitionKey(event), Value: payload},
		)
		produced = append(produced, event)
	}

	if len(records) == 0 {
		return nil, nil
	}

	produceCtx, cancel := context.WithTimeout(ctx, k.produceTimeout)
	defer cancel()
	start := monoStart()
	results := k.client.ProduceSync(produceCtx, records...)
	telemetry.ObserveAuditKafkaProduceLatency(sinceMs(start))

	var refused []coreaudit.Event

	for index, result := range results {
		if result.Err == nil {
			telemetry.IncAuditKafkaProduce("ok")

			continue
		}

		telemetry.IncAuditKafkaProduce("error")
		refused = append(refused, produced[index])
		k.noteRefusal(ctx, produced[index], result.Err)
	}

	if len(refused) == 0 && k.refusing.CompareAndSwap(true, false) {
		slog.InfoContext(ctx, "kafka.produce.recovered", slog.String("topic", k.topic))
	}

	return refused, nil
}

// noteRefusal logs a refused produce once per outage at Warn and at Debug
// after that, matching Record (TACK-320).
func (k *KafkaRecorder) noteRefusal(ctx context.Context, event coreaudit.Event, produceErr error) {
	attrs := []slog.Attr{
		slog.String("err", produceErr.Error()),
		slog.String("topic", k.topic),
		slog.String("event_id", eventIDForLog(event)),
		slog.String("verb", event.Verb),
	}
	if k.refusing.CompareAndSwap(false, true) {
		slog.LogAttrs(ctx, slog.LevelWarn, "kafka.produce.refusing", attrs...)

		return
	}

	slog.LogAttrs(ctx, slog.LevelDebug, "kafka.produce.failed", attrs...)
}
