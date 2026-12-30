package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/internal/cli"
)

// repairRecordOutcome records applied changes even after execution fails
// (TACK-452). Event identities derive from the changes, and the outbox inserts
// only absent events. Repeated recording does not create duplicate rows.
//
// A combined execution and recording failure returns both errors. Recording
// failures also log every applied identity for reconciliation; a rerun cannot
// rediscover renamed nodes. Recording uses a context independent of command
// cancellation to preserve evidence after interruptions and timeouts.
func repairRecordOutcome(
	ctx context.Context,
	report RepairReferenceReport,
	runErr error,
	execute bool,
	record func(context.Context) error,
) error {
	var recordErr error
	if execute {
		recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), repairRecordTimeout)
		recordErr = record(recordCtx)
		cancel()
		if recordErr != nil {
			logUnrecordedRepair(ctx, report, recordErr)
			if runErr == nil {
				return recordErr
			}
		}
	}

	if runErr == nil {
		return nil
	}

	wrapped := fmt.Errorf("repair reference uniqueness: %w", runErr)
	slog.ErrorContext(
		ctx,
		"repair.reference_uniqueness.failed",
		slog.Int("renamed_before_failure", len(report.Renumbered)),
		slog.Int("counters_seeded_before_failure", len(report.Counters)),
		slog.Int("keys_written_before_failure", len(report.Keys)),
		slog.String("err", wrapped.Error()),
	)
	if recordErr != nil {
		return errors.Join(wrapped, recordErr)
	}

	return wrapped
}

// unrecordedBatchSize bounds identities per fallback log line, not the total.
// Log every identity because a rerun cannot recover renamed nodes and a
// recording failure prevents writing the command report. Batches avoid the
// cost of a separate log line for every change during a large repair.
const unrecordedBatchSize = 50

// logUnrecordedRepair logs every applied, unrecorded change by identity.
// Reconciliation requires identities rather than counts.
func logUnrecordedRepair(ctx context.Context, report RepairReferenceReport, recordErr error) {
	slog.ErrorContext(
		ctx,
		"repair.reference_uniqueness.partial_record_failed",
		slog.Int("renamed", len(report.Renumbered)),
		slog.Int("counters_seeded", len(report.Counters)),
		slog.Int("keys_written", len(report.Keys)),
		slog.Int("identities_per_line", unrecordedBatchSize),
		slog.String("err", recordErr.Error()),
	)

	renames := make([]string, 0, len(report.Renumbered))
	for _, rename := range report.Renumbered {
		renames = append(renames, rename.NodeID.String()+" "+rename.From+" to "+rename.To)
	}

	logUnrecordedClass(ctx, "renames", renames, recordErr)

	counters := make([]string, 0, len(report.Counters))
	for _, counter := range report.Counters {
		counters = append(counters, counter.Key+"="+strconv.FormatInt(counter.Value, 10))
	}

	logUnrecordedClass(ctx, "counter seeds", counters, recordErr)

	keys := make([]string, 0, len(report.Keys))
	for _, key := range report.Keys {
		keys = append(keys, key.NodeID.String()+" "+key.Encoded)
	}

	logUnrecordedClass(ctx, "reference keys", keys, recordErr)
}

// logUnrecordedClass logs every identity in bounded batches. Each line includes
// its batch position and count to permit detecting truncated output.
func logUnrecordedClass(ctx context.Context, class string, identities []string, recordErr error) {
	total := len(identities)
	if total == 0 {
		return
	}

	batches := (total + unrecordedBatchSize - 1) / unrecordedBatchSize
	for batch := range batches {
		start := batch * unrecordedBatchSize
		end := min(start+unrecordedBatchSize, total)
		slog.ErrorContext(
			ctx,
			"repair.reference_uniqueness.unrecorded",
			slog.String("class", class),
			slog.Int("total", total),
			slog.Int("batch", batch+1),
			slog.Int("batches", batches),
			slog.String("identities", strings.Join(identities[start:end], "; ")),
			slog.String("err", recordErr.Error()),
		)
	}
}

// recordRepairReferenceRun records each reference change, counter seed, and
// key claim.
func recordRepairReferenceRun(
	ctx context.Context,
	factory *cli.Factory,
	report RepairReferenceReport,
) error {
	principal, err := factory.Audit().Identity.Resolve(ctx)
	if err != nil {
		wrapped := fmt.Errorf("resolve operator for the reference repair record: %w", err)
		slog.ErrorContext(
			ctx,
			"repair.reference_uniqueness.principal_failed",
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	return recordReferenceRepair(ctx, factory.Audit().Outbox, principal, report, clock.Now().UTC())
}
