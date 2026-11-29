package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"goodkind.io/tack/internal/audit"
)

type durableAuditRecorder struct {
	outbox audit.OutboxAppender
}

var errTiDBAuditOutboxRequired = errors.New("TiDB audit requires a FoundationDB outbox")

func buildTiDBAuditRuntime(ctx context.Context, outbox audit.OutboxAppender) (auditRuntime, error) {
	if outbox == nil {
		slog.ErrorContext(
			ctx,
			"audit.foundationdb_outbox_required",
			slog.Any("err", errTiDBAuditOutboxRequired),
		)

		return auditRuntime{Recorder: nil}, errTiDBAuditOutboxRequired
	}

	recorder := durableAuditRecorder{outbox: outbox}

	return auditRuntime{Recorder: audit.CanonicalRecorder{Inner: recorder}}, nil
}

func (r durableAuditRecorder) Record(ctx context.Context, event audit.Event) error {
	payload, err := audit.MarshalEvent(audit.MetadataOnlyAdmission(event))
	if err != nil {
		slog.ErrorContext(ctx, "audit.tidb_event_encode_failed", slog.Any("err", err))

		return fmt.Errorf("encode audit event %s: %w", event.EventID, err)
	}

	if !audit.FitsSingleRecord(payload) {
		err := fmt.Errorf(
			"audit event %s exceeds the outbox size: %w",
			event.EventID,
			audit.ErrEventNotRecorded,
		)
		slog.ErrorContext(ctx, "audit.tidb_event_size_invalid", slog.Any("err", err))

		return err
	}

	if err := r.outbox.Append(ctx, payload); err != nil {
		slog.ErrorContext(ctx, "audit.tidb_event_enqueue_failed", slog.Any("err", err))

		return fmt.Errorf("enqueue audit event %s: %w", event.EventID, err)
	}

	return nil
}
