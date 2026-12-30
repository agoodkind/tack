package audit

import (
	"fmt"
	"slices"

	"github.com/google/uuid"
)

func validateCompleteEvent(event Event) error {
	eventContext := event.Context
	switch {
	case event.EventID == uuid.Nil || event.Verb == "" || event.OccurredAt.IsZero():
		return errFormat2EventRequiresAnEventIDAVerbAndAnOccurrence
	case eventContext.OrgID == uuid.Nil || eventContext.OperationID == uuid.Nil || eventContext.StartedAt.IsZero():
		return errFormat2EventRequiresAnOrgIDAnOperationIDAnd
	case eventContext.Target == nil:
		return errFormat2EventRequiresATarget
	case event.Outcome == "":
		return errFormat2EventOutcomeRequired
	}

	if err := validateActor(event); err != nil {
		return err
	}

	if err := validateTarget(*eventContext.Target); err != nil {
		return err
	}

	if event.Entity.Type != eventContext.Target.Kind || event.Entity.ID != eventContext.Target.ID {
		return errEventEntityTypeAndIDMustMatchTheTargetKindAnd
	}

	if err := validatePhase(
		eventContext.OperationClass,
		eventContext.Phase,
		event.Outcome,
	); err != nil {
		return err
	}

	return validateOutcomeFields(event)
}

func validatePhase(class OperationClass, phase Phase, outcome Outcome) error {
	phases, known := allowedPhases[class]
	if !known {
		return validationError(fmt.Sprintf("operation class %q is unsupported", class))
	}

	if !slices.Contains(phases, phase) {
		return validationError(
			fmt.Sprintf("phase %q is invalid for operation class %s", phase, class),
		)
	}

	if phase == PhaseAttempt {
		if outcome != OutcomeAttempted {
			return errAttemptOutcome
		}

		return nil
	}

	if phase == PhaseIntent {
		if outcome != OutcomePending {
			return errIntentPhaseEventRequiresThePendingOutcome
		}

		return nil
	}

	if !isTerminalOutcome(outcome) {
		return validationError(fmt.Sprintf("outcome %q is not a terminal outcome", outcome))
	}

	if phase == PhaseChange && outcome != OutcomeCompleted {
		return errChangePhaseEventRequiresTheCompletedOutcome
	}

	return nil
}

func validateClassEvidence(event Event) error {
	eventContext := event.Context
	if eventContext.Phase == PhaseAttempt && (eventContext.Read != nil || event.Delta != nil) {
		return errAttemptEvidence
	}

	if eventContext.OperationClass != OperationRead {
		if eventContext.Read != nil {
			return errOnlyReadClassEventsCanSetReadEvidence
		}

		hasValue := event.Delta != nil &&
			(len(event.Delta.Before) != 0 || len(event.Delta.After) != 0)
		if eventContext.Phase == PhaseChange && !hasValue {
			return errChangePhaseEventRequiresAnOldOrNewValue
		}

		return nil
	}

	if event.Delta != nil {
		return errReadClassEventCannotSetADelta
	}

	if eventContext.Read == nil {
		if event.Outcome == OutcomeCompleted || event.Outcome == OutcomePartiallyCompleted {
			return errCompletedOrPartiallyCompletedReadRequiresRead
		}

		return nil
	}

	return validateReadEvidence(*eventContext.Read)
}
