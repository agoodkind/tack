package ops

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	tidbaudit "goodkind.io/tack/adapters/tidb/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

func auditDLQReader(ctx context.Context, factory *cli.Factory) (*tidbaudit.Reader, error) {
	if factory == nil || factory.Cfg == nil || strings.TrimSpace(factory.Cfg.AuditReaderDSN) == "" {
		err := errMissingAuditReaderDSN
		slog.ErrorContext(ctx, "audit.dlq.reader_dsn_missing", slog.String("err", err.Error()))

		return nil, err
	}

	reader, err := factory.OpenAuditReader(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "audit.dlq.reader_open_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf(
			"open the ledger reader for the dead-letter table from AUDIT_READER_DSN: %w",
			err,
		)
	}

	return reader, nil
}

func runAuditDLQInspect(ctx context.Context, f *cli.Factory, sink clispec.ResultSink) error {
	reader, err := auditDLQReader(ctx, f)
	if err != nil {
		return err
	}
	defer reader.Close()
	summaries, err := reader.SummarizeDeadLetters(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "audit.dlq.inspect_failed", slog.String("err", err.Error()))

		return fmt.Errorf("inspect the dead-letter table: %w", err)
	}

	result := auditDLQInspectResult{
		ResultMarker: clispec.ResultMarker{},
		Command:      "ops.audit.dlq.inspect",
		Rows:         0,
		ByError:      make([]auditDLQSummaryResult, 0, len(summaries)),
	}
	for _, summary := range summaries {
		result.Rows += summary.Count
		result.ByError = append(
			result.ByError,
			auditDLQSummaryResult{
				Error:  summary.Error,
				Count:  summary.Count,
				Oldest: summary.Oldest.UTC().Format(time.RFC3339),
				Newest: summary.Newest.UTC().Format(time.RFC3339),
			},
		)
	}

	if result.Rows > 0 {
		// Failed audit writes remain in the table until replay succeeds.
		// Error-level logging triggers the log alarm.
		slog.ErrorContext(
			ctx,
			"audit.dlq.non_empty",
			slog.Int("rows", result.Rows),
			slog.String(
				"err",
				fmt.Sprintf("%d audit events await replay after failed ledger writes", result.Rows),
			),
		)
	}

	return writeAuditDLQResult(ctx, sink, result)
}

func writeAuditDLQResult(
	ctx context.Context,
	sink clispec.ResultSink,
	result clispec.Result,
) error {
	if err := clispec.WriteJSONValue(ctx, sink, result); err != nil {
		slog.ErrorContext(ctx, "audit.dlq.report_failed", slog.String("err", err.Error()))

		return fmt.Errorf("write the dead-letter report: %w", err)
	}

	return nil
}
