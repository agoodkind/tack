package audit

import (
	"encoding/hex"
	"fmt"

	"github.com/google/uuid"
)

// sha256HexLength is the length of a SHA-256 digest in lowercase
// hexadecimal.
const sha256HexLength = 64

func validateActor(event Event) error {
	if event.Actor.Type == ActorUnauthenticated {
		if event.Actor.ID != uuid.Nil || event.Context.OrgID != systemOrgID {
			return errUnauthenticatedActorRequiresANilActorIDAndThe
		}

		return nil
	}

	if ActorKindCode(event.Actor.Type) == 0 || event.Actor.ID == uuid.Nil {
		return errFormat2EventRequiresAKnownActorKindAndANonNil
	}

	return nil
}

func validateTarget(target Target) error {
	switch target.Kind {
	case TargetKindNode:
		if target.ID == uuid.Nil || target.NodeType == "" {
			return errNodeTargetRequiresIDAndNodeType
		}
	case TargetKindRelationship:
		if target.SourceID == uuid.Nil || target.TargetID == uuid.Nil || target.RelationType == "" {
			return errRelationshipTargetRequiresSourceIDTargetIDAnd
		}
	case TargetKindResource:
		if target.URI == "" {
			return errResourceTargetRequiresURI
		}
	case TargetKindExternal:
		if target.Reference == "" {
			return errExternalTargetRequiresReference
		}
	default:
		return validationError(fmt.Sprintf("target kind %q is unsupported", target.Kind))
	}

	if target.OwnerID != uuid.Nil && target.Kind != TargetKindResource {
		return errOnlyAResourceTargetCanStateAnOwner
	}

	return nil
}

func validateOutcomeFields(event Event) error {
	eventContext := event.Context
	terminal := isTerminalOutcome(event.Outcome)
	if terminal == eventContext.CompletedAt.IsZero() {
		return errTerminalEventsRequireACompletionTimeAndPending
	}

	if terminal && eventContext.CompletedAt.Before(eventContext.StartedAt) {
		return errCompletionTimeCannotPrecedeTheStartTime
	}

	unsuccessful := terminal && event.Outcome != OutcomeCompleted
	if unsuccessful != (event.Error != nil) {
		return validationError(
			fmt.Sprintf(
				"outcome %q requires an error exactly when it is unsuccessful",
				event.Outcome,
			),
		)
	}

	if unsuccessful && event.Error.Code == "" {
		return errUnsuccessfulEventErrorRequiresACode
	}

	return validateCommittedSteps(event.Outcome, eventContext.CommittedSteps)
}

func validateCommittedSteps(outcome Outcome, steps []string) error {
	switch outcome {
	case OutcomePartiallyCompleted:
		if len(steps) == 0 {
			return errFormat2OutcomePartiallyCompletedRequiresAtLeast
		}

		return nil
	case OutcomeCompleted, OutcomeRefused, OutcomeFailed, OutcomeAttempted:
		if len(steps) != 0 {
			return validationError(
				fmt.Sprintf("format 2 outcome %q does not allow CommittedSteps", outcome),
			)
		}

		return nil
	case OutcomeIncomplete, OutcomePending, OutcomeOK, OutcomeError, OutcomeUnrecorded:
		return nil
	default:
		return validationError(fmt.Sprintf("audit does not define outcome %q", outcome))
	}
}

func validateReadEvidence(read ReadEvidence) error {
	if !isSHA256Hex(read.PayloadSHA256) || read.PayloadFormat == "" {
		return errReadEvidenceRequiresAValidPayloadSHA256Digest
	}

	needsManifest := read.Count > 0 || read.ManifestParts > 0 || read.ManifestSHA256 != ""
	if needsManifest && !isSHA256Hex(read.ManifestSHA256) {
		return errReadEvidenceWithReturnedIdentitiesRequiresA
	}

	return nil
}

func isSHA256Hex(value string) bool {
	if len(value) != sha256HexLength {
		return false
	}

	decoded, err := hex.DecodeString(value)

	return err == nil && hex.EncodeToString(decoded) == value
}
