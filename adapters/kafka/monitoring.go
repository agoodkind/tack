package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"

	"github.com/twmb/franz-go/pkg/kgo"
	"goodkind.io/tack/core/telemetry"
)

// processedSummary accumulates batch counts for one debug summary per N
// records.
type processedSummary struct {
	count        int
	verbCounts   map[string]int
	commitOffset int64
}

// observeLag publishes each partition's lag and warns at the configured
// threshold. Lag is HighWatermark minus (the last consumed offset plus one).
// An empty fetch reports HighWatermark as lag, including during idle polls.
func (c *Consumer) observeLag(ctx context.Context, fetches kgo.Fetches) {
	fetches.EachPartition(func(partition kgo.FetchTopicPartition) {
		var lastOffset int64 = -1

		for _, r := range partition.Records {
			if r.Offset > lastOffset {
				lastOffset = r.Offset
			}
		}

		var lag int64
		if lastOffset >= 0 {
			lag = partition.HighWatermark - (lastOffset + 1)
		} else {
			lag = partition.HighWatermark
		}

		if lag < 0 {
			lag = 0
		}

		telemetry.SetAuditConsumerLag(partition.Topic, partition.Partition, lag)
		if lag >= c.cfg.LagWarnMessages {
			slog.WarnContext(
				ctx,
				"consumer.lag.high",
				slog.String("topic", partition.Topic),
				slog.Int("partition", int(partition.Partition)),
				slog.Int64("lag", lag),
			)
		}
	})
}

const summaryVerbLimit = 5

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
		slog.Any("verb_breakdown_top5", topVerbs(c.summary.verbCounts, summaryVerbLimit)),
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

// topVerbs returns up to limit verb=count strings ordered by descending count,
// then ascending verb.
func topVerbs(counts map[string]int, limit int) []string {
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
	if len(pairs) > limit {
		pairs = pairs[:limit]
	}

	out := make([]string, 0, len(pairs))
	for _, p := range pairs {
		out = append(out, fmt.Sprintf("%s=%d", p.verb, p.count))
	}

	return out
}
