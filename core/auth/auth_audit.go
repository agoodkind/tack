package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/telemetry"
)

// hashBearer returns the first 16 hexadecimal characters of sha256(bearer).
// Audit events use it to correlate one client without storing the token.
func hashBearer(raw string) string {
	if raw == "" {
		return ""
	}

	sum := sha256.Sum256([]byte(raw))

	return hex.EncodeToString(sum[:8])
}

// emitAuthAudit adds the request fields to ev, validates it, and records it
// with rec. It records an event that fails validation, and the
// audit-consumer stores that event in the dead-letter table for repair. It
// logs a validation failure and continues. It returns an error when the
// recorder refuses the event, and the middleware then refuses the request
// instead of serving it unaudited.
func emitAuthAudit(
	ctx context.Context,
	rec audit.Recorder,
	r *http.Request,
	event audit.Event,
) error {
	event.Actor.IP = clientIP(r)
	event.Actor.UserAgent = r.UserAgent()
	event.Actor.RequestID = telemetry.RequestID(ctx)
	event.Context.Source = audit.SourceMCP
	event.Context.RequestID = telemetry.RequestID(ctx)
	event.Context.TraceID = telemetry.TraceID(ctx)
	if err := audit.ValidateEvent(event); err != nil {
		slog.ErrorContext(
			ctx,
			"auth.audit_event_invalid",
			slog.String("event_id", event.EventID.String()),
			slog.String("err", err.Error()),
		)
	}

	if err := rec.Record(ctx, event); err != nil {
		slog.ErrorContext(
			ctx,
			"audit.auth_record_failed",
			slog.String("verb", event.Verb),
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("record auth event %s: %w", event.Verb, err)
	}

	return nil
}

func clientIP(request *http.Request) string {
	if v := request.Header.Get("X-Forwarded-For"); v != "" {
		if before, _, ok := strings.Cut(v, ","); ok {
			return strings.TrimSpace(before)
		}

		return strings.TrimSpace(v)
	}

	return request.RemoteAddr
}
