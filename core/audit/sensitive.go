package audit

import (
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
)

// ProtectedValue pairs a delta reference with its subject ID and JSON value
// for storage in audit.pii.
type ProtectedValue struct {
	Ref       uuid.UUID       `json:"ref"`
	SubjectID uuid.UUID       `json:"subject_id"`
	Value     json.RawMessage `json:"value"`
}

// ProtectedReference replaces a raw delta value with a one-key JSON object
// containing the value's pii_ref UUID.
type ProtectedReference struct {
	PIIRef uuid.UUID `json:"pii_ref"`
}

// protectedReferenceKey is the JSON key for a protected value reference.
const protectedReferenceKey = "pii_ref"

// protectedSubject returns OwnerID when the target states an owner and ID
// otherwise.
func protectedSubject(target Target) uuid.UUID {
	if target.OwnerID != uuid.Nil {
		return target.OwnerID
	}

	return target.ID
}

// validateProtected requires exactly one Protected value per delta
// reference, valid JSON for each value, and SubjectID equal to the
// protectedSubject of Context.Target.
func validateProtected(event Event) error {
	references := map[uuid.UUID]bool{}
	if event.Delta != nil {
		var err error
		references, err = deltaReferences(event.Delta)
		if err != nil {
			return err
		}
	}

	if len(references) == 0 && len(event.Protected) == 0 {
		return nil
	}

	if event.Context.Target == nil {
		return errProtectedValuesRequireATarget
	}

	if len(references) != len(event.Protected) {
		return validationError(
			fmt.Sprintf(
				"delta has %d protected references for %d protected values",
				len(references),
				len(event.Protected),
			),
		)
	}

	for _, value := range event.Protected {
		switch {
		case value.SubjectID != protectedSubject(*event.Context.Target):
			return validationError(
				fmt.Sprintf(
					"protected value %s subject %s does not match target subject %s",
					value.Ref,
					value.SubjectID,
					protectedSubject(*event.Context.Target),
				),
			)
		case !references[value.Ref]:
			return validationError(
				fmt.Sprintf("protected value %s does not have a reference in the delta", value.Ref),
			)
		case !json.Valid(value.Value):
			return validationError(fmt.Sprintf("protected value %s is not valid JSON", value.Ref))
		}

		delete(references, value.Ref)
	}

	return nil
}

// deltaReferences collects protected references from top-level members of
// Before and After. It rejects nil and repeated references.
func deltaReferences(delta *Delta) (map[uuid.UUID]bool, error) {
	references := map[uuid.UUID]bool{}

	for _, record := range []json.RawMessage{delta.Before, delta.After} {
		if len(record) == 0 {
			continue
		}

		var members map[string]json.RawMessage
		if err := json.Unmarshal(record, &members); err != nil {
			continue
		}

		for _, member := range members {
			ref, found := protectedReference(member)
			if !found {
				continue
			}

			if ref == uuid.Nil {
				return nil, errDeltaHasAnInvalidProtectedReference
			}

			if references[ref] {
				return nil, validationError(
					fmt.Sprintf("delta repeats protected reference %s", ref),
				)
			}

			references[ref] = true
		}
	}

	return references, nil
}

// protectedReference returns the UUID and reports whether member is a
// one-key pii_ref object. It returns [uuid.Nil] and true when that object
// contains an invalid UUID.
func protectedReference(member json.RawMessage) (uuid.UUID, bool) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(member, &fields); err != nil || len(fields) != 1 {
		return uuid.Nil, false
	}

	if _, found := fields[protectedReferenceKey]; !found {
		return uuid.Nil, false
	}

	var reference ProtectedReference
	if err := json.Unmarshal(member, &reference); err != nil {
		return uuid.Nil, true
	}

	return reference.PIIRef, true
}
