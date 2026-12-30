package audit

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"goodkind.io/tack/core/telemetry"
)

// Redactor implements GDPR Right to Erasure for the audit ledger.
// The hash chain covers pii_ref, not the erased payload.
type Redactor struct {
	tidb *sql.DB
}

// Close releases the pool used to read and erase audit payloads.
//
// Command cleanup can call Close after successful or incomplete initialization.
//
//   - After NewTiDBRedactor succeeds, Close closes the supplied SQL pool.
//   - If initialization leaves the redactor nil, Close returns without a panic.
func (r *Redactor) Close() {
	if r != nil && r.tidb != nil {
		_ = r.tidb.Close()
	}
}

// CountUnredacted counts the given audit.pii rows that retain their
// payloads.
//
// The redactor role can SELECT from audit.pii without reading audit.events.
//
//	2
func (r *Redactor) CountUnredacted(ctx context.Context, refs []uuid.UUID) (int64, error) {
	if !r.configured() {
		return 0, errRedactorMissing
	}

	if len(refs) == 0 {
		return 0, nil
	}

	return r.tiDBRefBatches(ctx, refs, false)
}

// RedactPIIRefs erases the payloads of the given audit.pii rows and returns
// the number of changed rows.
//
// The caller resolves references through the reader within one org. The
// redactor does not read audit.events.
//
//	1
func (r *Redactor) RedactPIIRefs(ctx context.Context, refs []uuid.UUID) (int64, error) {
	ctx, span := telemetry.StartSpan(
		ctx,
		"audit.redact_pii_refs",
		trace.WithSpanKind(trace.SpanKindInternal),
		trace.WithAttributes(attribute.Int("audit.pii_ref_count", len(refs))),
	)
	defer span.End()
	ctx = telemetry.WithTraceLogger(ctx, slog.Int("pii_ref_count", len(refs)))
	if !r.configured() {
		return 0, errRedactorMissing
	}

	if len(refs) == 0 {
		return 0, nil
	}

	count, err := r.redactPIIRefs(ctx, refs)
	if err != nil {
		slog.ErrorContext(ctx, "audit.pii.redact_refs_failed", slog.String("err", err.Error()))

		return 0, fmt.Errorf("audit redact pii refs: %w", err)
	}

	telemetry.L(ctx).Info(
		"audit.pii.redacted",
		slog.Int("pii_ref_count", len(refs)),
		slog.Int64("redacted_count", count),
	)

	return count, nil
}

func (r *Redactor) redactPIIRefs(ctx context.Context, refs []uuid.UUID) (int64, error) {
	return r.tiDBRefBatches(ctx, refs, true)
}
