package audit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"goodkind.io/tack/core/clock"
)

func externalResult(intent Event, resolved OutcomeDetails) Event {
	now := clock.Now().UTC()
	result := intent
	result.EventID = uuid.Must(uuid.NewV7())
	result.OccurredAt = now
	result.Context.Phase = PhaseResult
	result.Context.CompletedAt = now
	if result.Context.CompletedAt.Before(result.Context.StartedAt) {
		result.Context.CompletedAt = result.Context.StartedAt
	}

	result.Outcome = resolved.Outcome
	result.Context.CommittedSteps = resolved.CommittedSteps
	result.Error = nil
	if resolved.Outcome != OutcomeCompleted {
		result.Error = &EventError{Code: resolved.FailureCode, Message: resolved.FailureMessage}
	}

	return result
}

func intentFailure(ctx context.Context, intent Event, err error) error {
	return externalFailure(
		ctx,
		"record external intent",
		intent.EventID,
		errors.Join(ErrExternalIntentNotSaved, err),
	)
}

func externalFailure(ctx context.Context, action string, eventID uuid.UUID, err error) error {
	wrapped := fmt.Errorf("%s %s: %w", action, eventID, err)
	slog.ErrorContext(
		ctx,
		"audit.external.record_failed",
		slog.String("action", action),
		slog.String("event_id", eventID.String()),
		slog.String("err", wrapped.Error()),
	)

	return notRecordedError{err: wrapped}
}
