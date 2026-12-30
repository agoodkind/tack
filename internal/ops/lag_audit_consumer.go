package ops

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	auditadapter "goodkind.io/tack/adapters/kafka"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

// auditOutboxCountPage bounds one FoundationDB outbox read while counting.
const auditOutboxCountPage = 500

// auditPartitionLag is the committed lag of one topic partition for one
// consumer group. Lag is the high-water mark minus the committed offset.
type auditPartitionLag struct {
	Group       string `json:"consumer_group"`
	Partition   int32  `json:"partition"`
	Committed   int64  `json:"committed_offset"`
	CommittedAt string `json:"committed_at,omitempty"`
	HighWater   int64  `json:"high_water_mark"`
	Lag         int64  `json:"lag"`
}

type auditConsumerOffsetsReport struct {
	clispec.ResultMarker

	Command                   string              `json:"command"`
	ReadAt                    string              `json:"read_at"`
	Topic                     string              `json:"topic"`
	Partitions                []auditPartitionLag `json:"partitions"`
	TotalLag                  int64               `json:"total_lag"`
	OperatorOutboxRows        int64               `json:"operator_outbox_rows"`
	OperatorOutboxOldest      string              `json:"operator_outbox_oldest,omitempty"`
	FoundationDBOutboxEntries int                 `json:"foundationdb_outbox_entries"`
}

// readAuditConsumerOffsets reads the committed offsets, the high-water marks,
// and both operator outbox remainders, and builds the report.
func readAuditConsumerOffsets(
	ctx context.Context,
	factory *cli.Factory,
) (auditConsumerOffsetsReport, error) {
	report := auditConsumerOffsetsReport{
		ResultMarker:              clispec.ResultMarker{},
		Command:                   "ops.audit.consumer_offsets",
		ReadAt:                    clock.Now().UTC().Format(time.RFC3339Nano),
		Topic:                     factory.Cfg.AuditKafkaTopic,
		Partitions:                nil,
		TotalLag:                  0,
		OperatorOutboxRows:        0,
		OperatorOutboxOldest:      "",
		FoundationDBOutboxEntries: 0,
	}
	brokers := strings.TrimSpace(factory.Cfg.AuditKafkaBrokers)
	if brokers == "" || strings.TrimSpace(factory.Cfg.AuditReaderDSN) == "" {
		err := errOpsAuditConsumerOffsetsNeedsAUDITREADERDSNAnd
		slog.ErrorContext(
			ctx,
			"audit.consumer_offsets.config_missing",
			slog.String("err", err.Error()),
		)

		return report, err
	}

	reader, err := factory.OpenAuditReader(ctx)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.consumer_offsets.reader_failed",
			slog.String("err", err.Error()),
		)

		return report, fmt.Errorf("open the ledger reader from AUDIT_READER_DSN: %w", err)
	}
	defer reader.Close()
	offsets, err := reader.ConsumerOffsets(ctx)
	if err != nil {
		return report, consumerOffsetsFailure(ctx, "read committed offsets", err)
	}

	marks, err := auditadapter.TopicHighWaterMarks(
		ctx,
		auditadapter.SplitBrokers(brokers),
		report.Topic,
	)
	if err != nil {
		return report, consumerOffsetsFailure(ctx, "read high-water marks", err)
	}

	report.Partitions, report.TotalLag = partitionLags(report.Topic, offsets, marks)
	remainder, err := reader.OperatorOutboxRemainder(ctx)
	if err != nil {
		return report, consumerOffsetsFailure(ctx, "read the operator outbox remainder", err)
	}

	report.OperatorOutboxRows = remainder.Rows
	if remainder.Oldest != nil {
		report.OperatorOutboxOldest = remainder.Oldest.UTC().Format(time.RFC3339Nano)
	}

	report.FoundationDBOutboxEntries, err = countFoundationDBOutbox(ctx, factory)

	return report, err
}
