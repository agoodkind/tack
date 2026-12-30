package audit

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
)

// AdmissionOutbox writes one batch of metadata-only access events.
type AdmissionOutbox struct {
	outbox BatchOutboxWriter
}

// NewAdmissionOutbox removes customer data before recording access events.
//
// AdmissionOutbox passes the complete batch to the underlying writer only
// after every event passes validation.
//
//   - Wrapping NewBatchAppendOutbox records each request batch in
//     one transaction.
//   - If that writer fails, AdmissionOutbox returns the error to the caller.
func NewAdmissionOutbox(outbox BatchOutboxWriter) AdmissionOutbox {
	return AdmissionOutbox{outbox: outbox}
}

// WriteOutboxBatch records all admissions before the caller runs the
// request.
//
// Each event retains the action, actor identity, target identity, and time.
//
//   - With valid events for two organizations, the underlying writer receives
//     one batch of two events.
//   - If the second event fails validation, the underlying writer does not
//     receive either event.
func (writer AdmissionOutbox) WriteOutboxBatch(ctx context.Context, events []Event) error {
	admissions := make([]Event, 0, len(events))
	for _, event := range events {
		admission := MetadataOnlyAdmission(event)
		if err := ValidateEvent(admission); err != nil {
			slog.ErrorContext(
				ctx,
				"audit.admission.invalid",
				slog.String("event_id", event.EventID.String()),
				slog.Any("err", err),
			)

			return fmt.Errorf("validate audit admission %s: %w", event.EventID, err)
		}

		admissions = append(admissions, admission)
	}

	if err := writer.outbox.WriteOutboxBatch(ctx, admissions); err != nil {
		slog.ErrorContext(ctx, "audit.admission.write_failed", slog.Any("err", err))

		return fmt.Errorf("save audit admissions: %w", err)
	}

	return nil
}

// MetadataOnlyAdmission returns an access event with identity and timing.
//
// MetadataOnlyAdmission removes request details, record values, personal
// data, and result data without changing the input event.
//
//   - An actor with an ID and email retains the ID but loses the email.
//   - An error with a code and message retains the code but loses the message.
//   - A target retains its ID but loses its display name and reference.
func MetadataOnlyAdmission(event Event) Event {
	var actor Actor
	actor.Type, actor.ID = event.Actor.Type, event.Actor.ID
	event.Actor = actor
	event.Entity.Name = ""
	event.Entity.Identifier = ""

	if event.Context.Target != nil {
		target := *event.Context.Target
		target.Name = ""
		target.Reference = ""
		if target.Kind == TargetKindExternal {
			target.Reference = event.Verb
		}

		if target.Kind == TargetKindResource && target.ID != uuid.Nil {
			target.URI = revisionResourceURI + target.ID.String()
		}

		event.Context.Target = &target
	}

	event.Context.RequestID = ""
	event.Context.TraceID = ""
	event.Context.Reason = ""
	event.Context.RequestPath = ""
	event.Context.Selection = nil
	event.Context.Read = nil
	event.Context.CommittedSteps = nil
	event.Delta = nil
	event.Extra = nil
	event.Protected = nil
	event.IdempotencyKey = ""

	if event.Error != nil {
		event.Error = &EventError{Code: event.Error.Code, Message: ""}
	}

	return event
}
