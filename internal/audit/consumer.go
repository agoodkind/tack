package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
	"goodkind.io/tack/internal/telemetry"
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
	cfg      ConsumerConfig
	kclient  *kgo.Client
	tidbpool *sql.DB

	notarizer *Notarizer

	stop    chan struct{}
	stopped chan struct{}
	once    sync.Once

	summary processedSummary
	// consecutiveFailures counts consecutive polls with failed batches.
	// Only the loop reads or writes it.
	consecutiveFailures int
}

// processedSummary accumulates batch counts for one debug summary per N
// records.
type processedSummary struct {
	count        int
	verbCounts   map[string]int
	commitOffset int64
}

func applyConsumerDefaults(cfg ConsumerConfig) ConsumerConfig {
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
		cfg.PollInterval = 250 * time.Millisecond
	}

	if cfg.NotarizerPeriod <= 0 {
		cfg.NotarizerPeriod = 60 * time.Second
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
// Repeated calls do not repeat the stop signal.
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
			for _, fe := range errs {
				// An idle poll can end with a synthetic context error from
				// franz-go. Ignore cancellation and deadline errors here;
				// continue logging genuine partition errors.
				if errors.Is(fe.Err, context.DeadlineExceeded) ||
					errors.Is(fe.Err, context.Canceled) {
					continue
				}

				slog.ErrorContext(
					ctx,
					"audit.consumer.fetch_err",
					slog.String("topic", fe.Topic),
					slog.Int("partition", int(fe.Partition)),
					slog.String("err", fe.Err.Error()),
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

// observeLag publishes each partition's lag and warns at the configured
// threshold. Lag is HighWatermark minus (the last consumed offset plus one).
// An empty fetch reports HighWatermark as lag, including during idle polls.
func (c *Consumer) observeLag(ctx context.Context, fetches kgo.Fetches) {
	fetches.EachPartition(func(p kgo.FetchTopicPartition) {
		var lastOffset int64 = -1

		for _, r := range p.Records {
			if r.Offset > lastOffset {
				lastOffset = r.Offset
			}
		}

		var lag int64
		if lastOffset >= 0 {
			lag = p.HighWatermark - (lastOffset + 1)
		} else {
			lag = p.HighWatermark
		}

		if lag < 0 {
			lag = 0
		}

		telemetry.SetAuditConsumerLag(p.Topic, p.Partition, lag)
		if lag >= c.cfg.LagWarnMessages {
			slog.WarnContext(
				ctx,
				"consumer.lag.high",
				slog.String("topic", p.Topic),
				slog.Int("partition", int(p.Partition)),
				slog.Int64("lag", lag),
			)
		}
	})
}

// recordSummary accumulates projected batches and logs every cfg.SummaryEvery
// records. It lists the five most frequent verbs, breaking ties alphabetically.
func (c *Consumer) recordSummary(ctx context.Context, records []*kgo.Record, commitOffset int64) {
	if c.summary.verbCounts == nil {
		c.summary.verbCounts = make(map[string]int)
	}

	c.summary.commitOffset = commitOffset

	for _, r := range records {
		c.summary.count++
		c.summary.verbCounts[verbFromRecord(r)]++
	}

	if c.summary.count < c.cfg.SummaryEvery {
		return
	}

	telemetry.L(ctx).Debug(
		"consumer.processed",
		slog.Int("count", c.summary.count),
		slog.Any("verb_breakdown_top5", topVerbs(c.summary.verbCounts, 5)),
		slog.Int64("commit_offset", c.summary.commitOffset),
	)
	c.summary.count = 0
	c.summary.verbCounts = make(map[string]int)
}

// verbFromRecord reads the JSON verb or returns _unparseable for invalid or
// missing verbs. Summaries count those records under that fallback value.
func verbFromRecord(rec *kgo.Record) string {
	var probe struct {
		Verb string `json:"verb"`
	}
	if err := json.Unmarshal(rec.Value, &probe); err != nil || probe.Verb == "" {
		return "_unparseable"
	}

	return probe.Verb
}

// topVerbs returns up to n verb=count strings ordered by descending count,
// then ascending verb.
func topVerbs(counts map[string]int, n int) []string {
	type pair struct {
		verb  string
		count int
	}

	pairs := make([]pair, 0, len(counts))
	for v, c := range counts {
		pairs = append(pairs, pair{v, c})
	}

	sort.Slice(
		pairs,
		func(i, j int) bool {
			if pairs[i].count != pairs[j].count {
				return pairs[i].count > pairs[j].count
			}

			return pairs[i].verb < pairs[j].verb
		},
	)
	if len(pairs) > n {
		pairs = pairs[:n]
	}

	out := make([]string, 0, len(pairs))
	for _, p := range pairs {
		out = append(out, fmt.Sprintf("%s=%d", p.verb, p.count))
	}

	return out
}

type topicPartition struct {
	Topic     string
	Partition int32
}

func groupByPartition(fetches kgo.Fetches) map[topicPartition][]*kgo.Record {
	out := map[topicPartition][]*kgo.Record{}

	iter := fetches.RecordIter()
	for !iter.Done() {
		r := iter.Next()
		key := topicPartition{Topic: r.Topic, Partition: r.Partition}
		out[key] = append(out[key], r)
	}

	return out
}

func (c *Consumer) projectBatch(
	ctx context.Context,
	tp topicPartition,
	records []*kgo.Record,
) error {
	return c.projectTiDBBatch(ctx, tp, records)
}

var errMalformedPayload = errors.New("malformed payload")

// preparedEvent caches decoded fields and their JSON encodings for chain
// insertion.
type preparedEvent struct {
	Event       Event
	EventID     uuid.UUID
	Shard       int16
	ContextJSON []byte
	DeltaJSON   []byte
	PIIRef      uuid.UUID
}

// unmarshalRecord decodes an Event and prepares derived fields. Malformed
// payload errors tell the consumer to record a dead letter.
func unmarshalRecord(ctx context.Context, rec *kgo.Record) (preparedEvent, error) {
	var ev Event
	if err := json.Unmarshal(rec.Value, &ev); err != nil {
		slog.WarnContext(ctx, "audit.consumer.malformed_json", slog.String("err", err.Error()))
		return preparedEvent{}, fmt.Errorf("%w: %w", errMalformedPayload, err)
	}

	return prepareEvent(ctx, ev)
}

// prepareEvent validates the decoded event, normalizes correlation fields,
// and computes its shard and JSON fields for ledger insertion.
// Both plain records and assembled events use this preparation.
func prepareEvent(ctx context.Context, ev Event) (preparedEvent, error) {
	if ev.OccurredAt.IsZero() {
		slog.WarnContext(ctx, "audit.consumer.malformed_no_occurred_at")
		return preparedEvent{}, fmt.Errorf("%w: occurred_at missing", errMalformedPayload)
	}

	canonicalizeCorrelation(&ev)

	if ev.EventID == uuid.Nil {
		slog.WarnContext(ctx, "audit.consumer.malformed_no_event_id")
		return preparedEvent{}, fmt.Errorf("%w: event_id missing", errMalformedPayload)
	}

	eventID := ev.EventID
	shard := shardOf(ev.Actor.ID, eventID)

	contextJSON, err := json.Marshal(ev.Context)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.consumer.marshal_context_failed",
			slog.String("err", err.Error()),
		)

		return preparedEvent{}, fmt.Errorf("marshal context: %w", err)
	}

	deltaJSON := []byte("null")
	if ev.Delta != nil {
		deltaJSON, err = json.Marshal(ev.Delta)
		if err != nil {
			slog.ErrorContext(
				ctx,
				"audit.consumer.marshal_delta_failed",
				slog.String("err", err.Error()),
			)

			return preparedEvent{}, fmt.Errorf("marshal delta: %w", err)
		}
	}

	return preparedEvent{
		Event:       ev,
		EventID:     eventID,
		Shard:       shard,
		ContextJSON: contextJSON,
		DeltaJSON:   deltaJSON,
		PIIRef:      uuid.Nil,
	}, nil
}

// rowHashInput contains the fields used to construct one chain hash payload.
type rowHashInput struct {
	Event       Event
	EventID     uuid.UUID
	Shard       int16
	Seq         int64
	PIIRef      uuid.UUID
	ContextJSON []byte
	DeltaJSON   []byte
	LastHash    []byte
	Version     int16
}

// hashRowForEvent computes the chain hash for both consumer and YBRecorder
// appends through appendChainRow.
func hashRowForEvent(in rowHashInput) ([]byte, error) {
	// Version 3 hashes the microsecond precision stored by TIMESTAMPTZ.
	// Versions 1 and 2 hashed producer nanoseconds that the database did not
	// store. Verification tries every lost remainder for those rows (TACK-445).
	eventTime := in.Event.OccurredAt.UTC().Format(time.RFC3339Nano)
	if in.Version == auditHashVersion3 {
		eventTime = in.Event.OccurredAt.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)
	}

	payload := rowHashPayloadV1{
		OrgID:       in.Event.Context.OrgID,
		Shard:       in.Shard,
		Seq:         in.Seq,
		EventID:     in.EventID,
		EventTime:   eventTime,
		ActorID:     in.Event.Actor.ID,
		ActorKind:   in.Event.Actor.Type,
		Action:      in.Event.Verb,
		EntityKind:  in.Event.Entity.Type,
		EntityID:    in.Event.Entity.ID,
		PIIRef:      in.PIIRef,
		Context:     json.RawMessage(in.ContextJSON),
		Delta:       json.RawMessage(in.DeltaJSON),
		Idempotency: in.Event.IdempotencyKey,
	}
	payloadV2 := rowHashPayloadV2{
		rowHashPayloadV1: payload,
		Outcome:          in.Event.Outcome,
		Error:            in.Event.Error,
		Extra:            in.Event.Extra,
	}
	switch in.Version {
	case auditHashVersion1:
		return hashRow(in.LastHash, payload)
	case auditHashVersion2:
		return hashRow(in.LastHash, payloadV2)
	case auditHashVersion3:
		// Hash the version to prevent relabeling a version 3 row as version 2.
		// Their other fields and whole-microsecond timestamps can match.
		return hashRow(
			in.LastHash,
			rowHashPayloadV3{rowHashPayloadV2: payloadV2, HashVersion: in.Version},
		)
	default:
		return nil, fmt.Errorf("unsupported audit hash version %d", in.Version)
	}
}

const (
	auditHashVersion1 int16 = 1
	auditHashVersion2 int16 = 2
	auditHashVersion3 int16 = 3
	// auditHashVersionCurrent sets both the hash payload version and the stored
	// hash_version column in appendChainRow.
	auditHashVersionCurrent = auditHashVersion3
)

type rowHashPayloadV1 struct {
	OrgID       uuid.UUID       `json:"org_id"`
	Shard       int16           `json:"shard"`
	Seq         int64           `json:"seq"`
	EventID     uuid.UUID       `json:"event_id"`
	EventTime   string          `json:"event_time"`
	ActorID     uuid.UUID       `json:"actor_id"`
	ActorKind   ActorType       `json:"actor_kind"`
	Action      string          `json:"action"`
	EntityKind  string          `json:"entity_kind"`
	EntityID    uuid.UUID       `json:"entity_id"`
	PIIRef      uuid.UUID       `json:"pii_ref"`
	Context     json.RawMessage `json:"context"`
	Delta       json.RawMessage `json:"delta"`
	Idempotency string          `json:"idempotency"`
}

type rowHashPayloadV2 struct {
	rowHashPayloadV1
	Outcome Outcome         `json:"outcome"`
	Error   *EventError     `json:"error"`
	Extra   json.RawMessage `json:"extra"`
}

type rowHashPayloadV3 struct {
	rowHashPayloadV2
	HashVersion int16 `json:"hash_version"`
}

// hasPII reports whether an actor includes nonempty personal data for
// audit.pii.
func hasPII(a Actor) bool {
	return a.Email != "" || a.Name != "" || a.IP != "" || a.UserAgent != "" || a.APITokenLabel != ""
}

const (
	actorKindUnknown         int16 = 0
	actorKindUser            int16 = 1
	actorKindService         int16 = 2
	actorKindSystem          int16 = 3
	actorKindToken           int16 = 4
	actorKindOperator        int16 = 5
	actorKindUnauthenticated int16 = 6
)

func actorKindCode(t ActorType) int16 {
	switch t {
	case ActorUser:
		return actorKindUser
	case ActorService:
		return actorKindService
	case ActorSystem:
		return actorKindSystem
	case ActorToken:
		return actorKindToken
	case ActorOperator:
		return actorKindOperator
	case ActorUnauthenticated:
		return actorKindUnauthenticated
	default:
		return actorKindUnknown
	}
}
