package audit

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
	coreaudit "goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/telemetry"
)

// KafkaRecorder synchronously publishes JSON events to Kafka with acks=all
// and idempotence enabled. The consumer projects them into audit.events.
// Produce failures return an error to the caller.
type KafkaRecorder struct {
	client         *kgo.Client
	topic          string
	produceTimeout time.Duration
	// refusing tracks an outage from the first failed produce to the next success.
	refusing atomic.Bool
}

// KafkaConfig configures the producer. Brokers and Topic are required.
// Zero values use defaults for the other fields.
type KafkaConfig struct {
	// Brokers lists bootstrap addresses used to discover the cluster.
	Brokers []string

	// Topic selects the audit topic without parsing its name.
	Topic string

	// ClientID identifies the producer in broker metrics and logs.
	ClientID string

	// ProduceTimeout caps one Record call. Nonpositive values use 15 seconds.
	ProduceTimeout time.Duration
}

func applyKafkaDefaults(cfg KafkaConfig) KafkaConfig {
	if cfg.ProduceTimeout <= 0 {
		// Allow recovery across Kafka's nine-second broker lease and franz-go's
		// five-second metadata minimum age. A ten-second timeout expired before
		// recovery from single-broker failures.
		const defaultProduceTimeout = 15 * time.Second
		cfg.ProduceTimeout = defaultProduceTimeout
	}

	if cfg.ClientID == "" {
		cfg.ClientID = "tack-audit-producer"
	}

	return cfg
}

// NewKafkaRecorder constructs a client with lazy connections.
//
// Record reports connection failures when it publishes an event.
//
//	KafkaConfig{Brokers: []string{"broker:9092"}, Topic: "audit.events.v1"}
func NewKafkaRecorder(cfg KafkaConfig) (*KafkaRecorder, error) {
	if len(cfg.Brokers) == 0 {
		return nil, errAuditKafkaAtLeastOneBrokerRequired
	}

	if cfg.Topic == "" {
		return nil, errAuditKafkaTopicRequired
	}

	cfg = applyKafkaDefaults(cfg)
	const producerLinger = 5 * time.Millisecond
	opts := []kgo.Opt{
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.ClientID(cfg.ClientID),
		kgo.DefaultProduceTopic(cfg.Topic),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.ProducerBatchCompression(kgo.Lz4Compression()),
		kgo.ProducerLinger(producerLinger),
		kgo.ProduceRequestTimeout(cfg.ProduceTimeout),
		kgo.RecordDeliveryTimeout(cfg.ProduceTimeout),
	}
	client, err := kgo.NewClient(opts...)
	if err != nil {
		slog.Error("audit.kafka.client_init_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("audit kafka: new client: %w", err)
	}

	return &KafkaRecorder{
		client:         client,
		topic:          cfg.Topic,
		produceTimeout: cfg.ProduceTimeout,
		refusing:       atomic.Bool{},
	}, nil
}

// Record publishes JSON synchronously and returns produce failures.
//
// It preserves the EventID and OccurredAt values from CanonicalRecorder.
//
//	Event{Verb: "issue.created"}
func (k *KafkaRecorder) Record(ctx context.Context, event coreaudit.Event) error {
	payload, err := coreaudit.MarshalEvent(event)
	if err != nil {
		telemetry.IncAuditDropped(event.Verb, "kafka_marshal")
		telemetry.IncAuditKafkaProduce("error")

		return fmt.Errorf("encode audit event %s: %w", event.EventID, err)
	}

	produceCtx, cancel := context.WithTimeout(ctx, k.produceTimeout)
	defer cancel()
	eventID := eventIDForLog(event)
	rec := &kgo.Record{
		Topic: k.topic,
		Key:   coreaudit.PartitionKey(event),
		Value: payload,
	}
	telemetry.IncAuditKafkaProduceInflight()
	telemetry.CountSyncProduce(ctx)
	start := monoStart()
	res := k.client.ProduceSync(produceCtx, rec)
	telemetry.DecAuditKafkaProduceInflight()
	telemetry.ObserveAuditKafkaProduceLatency(sinceMs(start))
	if produceErr := res.FirstErr(); produceErr != nil {
		telemetry.IncAuditKafkaProduce("error")
		// Log the first refusal at Warn and later refusals at Debug until
		// recovery (TACK-320). The caller records whether spill storage saved
		// the event or both recording attempts failed.
		if k.refusing.CompareAndSwap(false, true) {
			slog.WarnContext(
				ctx,
				"kafka.produce.refusing",
				slog.String("err", produceErr.Error()),
				slog.String("topic", k.topic),
				slog.String("event_id", eventID),
				slog.String("verb", event.Verb),
			)
		} else {
			slog.DebugContext(
				ctx,
				"kafka.produce.failed",
				slog.String("err", produceErr.Error()),
				slog.String("topic", k.topic),
				slog.String("event_id", eventID),
				slog.String("verb", event.Verb),
			)
		}

		return fmt.Errorf("audit kafka produce verb=%s: %w", event.Verb, produceErr)
	}

	telemetry.IncAuditKafkaProduce("ok")
	if k.refusing.CompareAndSwap(true, false) {
		slog.InfoContext(ctx, "kafka.produce.recovered", slog.String("topic", k.topic))
	}

	telemetry.L(ctx).Debug(
		"audit.kafka.produced",
		slog.String("verb", event.Verb),
		slog.String("topic", k.topic),
		slog.Int("payload_bytes", len(payload)),
		slog.String("event_id", eventID),
	)

	return nil
}

// eventIDForLog prefers EventID, then IdempotencyKey, then joined actor and
// entity IDs for correlating produce failures.
func eventIDForLog(event coreaudit.Event) string {
	if event.EventID != uuid.Nil {
		return event.EventID.String()
	}

	if event.IdempotencyKey != "" {
		return event.IdempotencyKey
	}

	return event.Actor.ID.String() + ":" + event.Entity.ID.String()
}

// Close flushes and closes the client with a background-context deadline
// independent of request cancellation, including SIGINT cancellation.
//
// Close returns nil after a successful flush.
//
//	nil
func (k *KafkaRecorder) Close() error {
	return k.CloseContext(context.Background())
}

// CloseContext flushes and closes the client within the supplied context and
// the configured produce timeout.
//
// A successful flush returns nil.
//
//	nil
func (k *KafkaRecorder) CloseContext(ctx context.Context) error {
	if k == nil || k.client == nil {
		return nil
	}

	flushCtx, cancel := context.WithTimeout(ctx, k.produceTimeout)
	defer cancel()
	if err := k.client.Flush(flushCtx); err != nil {
		slog.ErrorContext(ctx, "audit.kafka.flush_failed", slog.String("err", err.Error()))
		k.client.Close()

		return fmt.Errorf("audit kafka flush: %w", err)
	}

	k.client.Close()

	return nil
}

// SplitBrokers trims comma-separated addresses and discards empty entries.
//
// Each address can include a port.
//
//	"broker1:9092, broker2:9092"
func SplitBrokers(s string) []string {
	if s == "" {
		return nil
	}

	parts := strings.Split(s, ",")

	out := make([]string, 0, len(parts))
	for _, address := range parts {
		address = strings.TrimSpace(address)
		if address == "" {
			continue
		}

		out = append(out, address)
	}

	return out
}
