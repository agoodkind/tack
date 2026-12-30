package audit

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

var (
	errAttemptOutcome  = errors.New("an access attempt requires the attempted outcome")
	errAttemptEvidence = errors.New("an access attempt cannot include results or changes")
)

// ValidateEvent checks format rules and rejects unsupported versions.
//
// Format 0 events cannot set format 2 context fields, terminal outcomes, or
// Protected, and cannot use the unauthenticated actor kind. Format 2 events
// require an outcome, evidence for their operation class, and exactly one
// valid JSON Protected value per delta reference with SubjectID equal to
// Context.Target.OwnerID when the target states an owner and to
// Context.Target.ID otherwise.
//
//	AuditFormatVersion: 2
func ValidateEvent(event Event) error {
	return validateEventContract(event, true)
}

// validateStoredEvent checks format rules without comparing Protected
// values with delta references. Ledger rows store the references, and
// audit.pii stores the values.
func validateStoredEvent(event Event) error {
	return validateEventContract(event, false)
}

// validateEventContract checks supported format rules and includes the event
// ID in each error. For format 2, pairProtected also enables validation of
// protected values against delta references.
func validateEventContract(event Event, pairProtected bool) error {
	var err error
	switch format := event.Context.AuditFormatVersion; {
	case format != AuditFormatRevision && hasRevisionDigest(event.Delta):
		err = errRevisionFormat
	case format == AuditFormatLegacy:
		err = validateLegacyEvent(event)
	case format == AuditFormatComplete:
		err = validateCompleteEvent(event)
		if err == nil {
			err = validateClassEvidence(event)
		}

		if err == nil && pairProtected {
			err = validateProtected(event)
		}
	case format == AuditFormatRevision:
		err = validateRevisionEvent(event)
	default:
		err = validationError(
			fmt.Sprintf("audit format version %d is unsupported", event.Context.AuditFormatVersion),
		)
	}

	if err != nil {
		return validationError(fmt.Sprintf("audit event %s: %s", event.EventID, err.Error()))
	}

	return nil
}

// ValidateSpec checks an operation definition for a verb, a target
// extractor, a safe input selector, and a supported class.
//
// It rejects read definitions that mutate and change definitions that do not
// mutate.
//
//	Verb: ""
func ValidateSpec(spec Spec) error {
	switch {
	case spec.Verb == "":
		return errAuditSpecDefinitionRequiresAVerb
	case spec.Targets == nil:
		return validationError(
			fmt.Sprintf("audit spec %s: definition requires a target extractor", spec.Verb),
		)
	case spec.SafeInput == nil:
		return validationError(
			fmt.Sprintf("audit spec %s: definition requires a safe input selector", spec.Verb),
		)
	}

	switch spec.Class {
	case OperationRead:
		if spec.Mutates || spec.Atomic {
			return validationError(
				fmt.Sprintf(
					"audit spec %s: read definition cannot set Mutates or Atomic",
					spec.Verb,
				),
			)
		}
	case OperationDatabaseChange, OperationExternal:
		if !spec.Mutates || spec.Reads {
			return validationError(
				fmt.Sprintf(
					"audit spec %s: %s definition requires Mutates and cannot set Reads",
					spec.Verb,
					spec.Class,
				),
			)
		}

		if spec.Class == OperationExternal && spec.Atomic {
			return validationError(
				fmt.Sprintf("audit spec %s: external definition cannot set Atomic", spec.Verb),
			)
		}
	default:
		return validationError(
			fmt.Sprintf("audit spec %s: operation class %q is unsupported", spec.Verb, spec.Class),
		)
	}

	return nil
}

// ValidateChange checks a changed record before a writer records it.
//
// It requires an event ID, a valid target, and an old or new value that is
// valid JSON.
//
//	Effect: The writer rejects a change without an event ID.
func ValidateChange(change Change) error {
	if change.EventID == uuid.Nil {
		return errAuditChangeRecordChangeRequiresAnEventID
	}

	if err := validateTarget(change.Target); err != nil {
		return validationError(fmt.Sprintf("audit change %s: %s", change.EventID, err.Error()))
	}

	if len(change.Before) == 0 && len(change.After) == 0 {
		return validationError(
			fmt.Sprintf("audit change %s: record requires an old or new value", change.EventID),
		)
	}

	for _, value := range []json.RawMessage{change.Before, change.After} {
		if len(value) != 0 && !json.Valid(value) {
			return validationError(
				fmt.Sprintf("audit change %s: change value must be valid JSON", change.EventID),
			)
		}
	}

	return nil
}
