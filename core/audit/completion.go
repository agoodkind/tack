package audit

import (
	"fmt"
	"log/slog"

	"github.com/google/uuid"
)

// CheckReadCompletion checks the final event against the admission template,
// encodes it with its targets, and checks that the transport digest matches.
//
// It rejects an incomplete outcome because only recovery saves that outcome.
//
//	ErrReadIdentityChanged
func CheckReadCompletion(template Event, completion ReadCompletion) (EncodedEvent, error) {
	final := completion.Event
	if !sameReadIdentity(template, final) {
		slog.Error(
			"audit.read_lifecycle.identity_changed",
			slog.String("event_id", final.EventID.String()),
			slog.String("err", ErrReadIdentityChanged.Error()),
		)

		return EncodedEvent{}, fmt.Errorf(
			"check audit read %s: %w",
			final.EventID,
			ErrReadIdentityChanged,
		)
	}

	if final.Outcome == OutcomeIncomplete {
		return EncodedEvent{}, validationError(
			fmt.Sprintf(
				"check audit read %s: only recovery saves the incomplete outcome",
				final.EventID,
			),
		)
	}

	if err := ValidateEvent(final); err != nil {
		return EncodedEvent{}, validationError(
			fmt.Sprintf("check audit read %s: %s", final.EventID, err.Error()),
		)
	}

	encoded, err := EncodeEvent(final, completion.Targets)
	if err != nil {
		return EncodedEvent{}, err
	}

	if encoded.TransportDigest != completion.Digest {
		return EncodedEvent{}, validationError(
			fmt.Sprintf(
				"check audit read %s: digest differs from the encoded event",
				final.EventID,
			),
		)
	}

	return encoded, nil
}

// sameReadIdentity checks that finalization preserves the actor, event
// identity, operation context, and start time.
func sameReadIdentity(template, final Event) bool {
	templateContext, finalContext := template.Context, final.Context

	return template.EventID == final.EventID && template.Verb == final.Verb &&
		template.Actor == final.Actor &&
		templateContext.OrgID == finalContext.OrgID &&
		templateContext.OperationID == finalContext.OperationID &&
		templateContext.ParentOperationID == finalContext.ParentOperationID &&
		templateContext.StartedAt.Equal(finalContext.StartedAt) &&
		templateContext.AuditFormatVersion == finalContext.AuditFormatVersion &&
		templateContext.OperationClass == finalContext.OperationClass &&
		templateContext.Phase == finalContext.Phase
}

// ConfirmsReadCommit reports whether a terminal receipt confirms an earlier
// finalization by the same owner with the same digest.
//
// A different owner cannot confirm the prior commit.
//
//	false
func ConfirmsReadCommit(
	receiptOwner uuid.UUID,
	receiptDigest string,
	receiptOutcome Outcome,
	completion ReadCompletion,
) bool {
	return receiptOwner == completion.Token.Owner && receiptDigest == completion.Digest &&
		receiptOutcome != OutcomeIncomplete
}
