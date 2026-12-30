package telemetry

import (
	"expvar"
	"strconv"
)

// Audit pipeline metrics. The producer (Kafka) and the consumer
// (audit-consumer projector) each get their own expvar handles so the
// operator can drill in without cross-correlating every signal in
// /debug/vars at once.
//
// Histograms are emulated with two [expvar.Map] instances per metric: one
// recording bucket counts keyed by an upper-bound label ("le_<value>" or
// "le_+Inf"), and one recording the cumulative sum and observation count
// under fixed keys "sum" and "count". The bucket layout is fixed at import
// time so the operator can scrape it directly.
var (
	// audit_kafka_produce_total{result="ok|error"}.
	auditKafkaProduceTotal = expvar.NewMap("tack_audit_kafka_produce_total")
	// audit_kafka_produce_latency_ms histogram (buckets + sum/count map).
	auditKafkaProduceLatencyMs    = expvar.NewMap("tack_audit_kafka_produce_latency_ms")
	auditKafkaProduceLatencyStats = expvar.NewMap("tack_audit_kafka_produce_latency_ms_stats")
	// audit_kafka_produce_inflight gauge.
	auditKafkaProduceInflight = expvar.NewInt("tack_audit_kafka_produce_inflight")

	// audit_consumer_lag_messages{topic,partition} gauge map.
	auditConsumerLagMessages = expvar.NewMap("tack_audit_consumer_lag_messages")
	// audit_consumer_processed_total{result="ok|error|skip"}.
	auditConsumerProcessedTotal = expvar.NewMap("tack_audit_consumer_processed_total")
	// audit_consumer_batch_latency_ms histogram (poll-to-commit).
	auditConsumerBatchLatencyMs    = expvar.NewMap("tack_audit_consumer_batch_latency_ms")
	auditConsumerBatchLatencyStats = expvar.NewMap("tack_audit_consumer_batch_latency_ms_stats")
	// audit_consumer_offset_committed{topic,partition} gauge map.
	auditConsumerOffsetCommitted = expvar.NewMap("tack_audit_consumer_offset_committed")
	// audit_consumer_dead_lettered_total counts the records this process
	// wrote to the dead-letter table instead of the ledger since it started,
	// whether the payload did not decode or the ledger refused the insert.
	// It only ever grows; what is waiting in the table right now is read
	// with ops audit dlq inspect.
	auditConsumerDeadLettered = expvar.NewInt("tack_audit_consumer_dead_lettered_total")

	// audit_partition_headroom_weeks gauge: count of future weekly partitions
	// beyond the one covering now(). A stalled partition-manager shows up here
	// before audit.events runs out of partitions.
	auditPartitionHeadroomWeeks = expvar.NewInt("tack_audit_partition_headroom_weeks")
	// audit_partition_maintenance_total{result="ok|error"}.
	auditPartitionMaintenanceTotal = expvar.NewMap("tack_audit_partition_maintenance_total")
)

// latencyBucketsMs is the upper-bound layout for millisecond latency
// histograms. The list is intentionally short so /debug/vars stays cheap to
// scrape; it covers the spread an operator cares about during incident
// triage (sub-ms produce up to a 5s timeout).
var latencyBucketsMs = []float64{1, 5, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000, 10000}

// IncAuditKafkaProduce records one produce attempt outcome (result is "ok"
// or "error").
//
// Successful attempts and errors have separate counts.
//
//	{"ok":12,"error":1}
func IncAuditKafkaProduce(result string) { auditKafkaProduceTotal.Add(result, 1) }

// ObserveAuditKafkaProduceLatency records one produce latency sample in
// milliseconds.
//
// One sample of four milliseconds updates both the count and the sum.
//
//	{"count":1,"sum":4}
func ObserveAuditKafkaProduceLatency(ms float64) {
	observeHistogram(
		auditKafkaProduceLatencyMs,
		auditKafkaProduceLatencyStats,
		ms,
		latencyBucketsMs,
	)
}

// IncAuditKafkaProduceInflight increments the inflight gauge before a
// produce call.
//
// The first active call takes the gauge from zero to one.
//
//	tack_audit_kafka_produce_inflight: 1
func IncAuditKafkaProduceInflight() { auditKafkaProduceInflight.Add(1) }

// DecAuditKafkaProduceInflight decrements the inflight gauge after a
// produce call.
//
// The final completed call takes the gauge back to zero.
//
//	tack_audit_kafka_produce_inflight: 0
func DecAuditKafkaProduceInflight() { auditKafkaProduceInflight.Add(-1) }

// SetAuditConsumerLag publishes the latest lag value for one
// topic/partition.
//
// The metric joins the topic and partition with a colon.
//
//	{"audit.events.v1:3":42}
func SetAuditConsumerLag(topic string, partition int32, lag int64) {
	key := topic + ":" + strconv.FormatInt(int64(partition), 10)
	auditConsumerLagMessages.Set(key, &expvarInt64{value: lag})
}

// IncAuditConsumerDeadLettered counts one record written to the dead-letter
// table instead of the ledger, undecodable or refused alike.
//
// A first failure sent to the table increases the total to one.
//
//	tack_audit_consumer_dead_lettered_total: 1
func IncAuditConsumerDeadLettered() { auditConsumerDeadLettered.Add(1) }

// IncAuditConsumerProcessed records one record outcome (result is "ok",
// "error", or "skip").
//
// Each batch increases the count for its outcome by n records.
//
//	{"ok":8,"skip":2}
func IncAuditConsumerProcessed(result string, n int64) {
	auditConsumerProcessedTotal.Add(result, n)
}

// ObserveAuditConsumerBatchLatency records one poll-to-commit batch latency
// sample in milliseconds.
//
// One batch of twelve milliseconds updates both the count and the sum.
//
//	{"count":1,"sum":12}
func ObserveAuditConsumerBatchLatency(ms float64) {
	observeHistogram(
		auditConsumerBatchLatencyMs,
		auditConsumerBatchLatencyStats,
		ms,
		latencyBucketsMs,
	)
}

// SetAuditConsumerOffsetCommitted publishes the most recently committed
// offset for one topic/partition.
//
// The metric joins the topic and partition with a colon.
//
//	{"audit.events.v1:3":250}
func SetAuditConsumerOffsetCommitted(topic string, partition int32, offset int64) {
	key := topic + ":" + strconv.FormatInt(int64(partition), 10)
	auditConsumerOffsetCommitted.Set(key, &expvarInt64{value: offset})
}

// SetAuditPartitionHeadroomWeeks publishes the current count of future
// weekly partitions available beyond now().
//
// Four future partitions provide four weeks of headroom.
//
//	tack_audit_partition_headroom_weeks: 4
func SetAuditPartitionHeadroomWeeks(weeks int64) { auditPartitionHeadroomWeeks.Set(weeks) }

// IncAuditPartitionMaintenance records one maintenance run outcome (result
// is "ok" or "error").
//
// Each result has its own count.
//
//	{"ok":5,"error":1}
func IncAuditPartitionMaintenance(result string) { auditPartitionMaintenanceTotal.Add(result, 1) }
