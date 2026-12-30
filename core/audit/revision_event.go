package audit

import (
	"encoding/json"
	"errors"
	"time"
)

var (
	errRevisionFormat  = errors.New("record digests require format 3")
	errRevisionPhase   = errors.New("format 3 requires a committed record change")
	errRevisionPayload = errors.New(
		"format 3 cannot store record values or additional payloads",
	)
	errRevisionRequired = errors.New("format 3 requires an old or new record digest")
	errRevisionEncoded  = errors.New(
		"format 3 record digest must use lowercase hexadecimal SHA-256",
	)
	errRevisionActor       = errors.New("format 3 allows only actor type and ID")
	errRevisionTarget      = errors.New("format 3 cannot store target names or references")
	errRevisionResource    = errors.New("format 3 resource URI must identify the target by ID")
	errRevisionNonResource = errors.New("format 3 allows a URI only for resource targets")
	errRevisionRequest     = errors.New("format 3 cannot store request details")
)

// RevisionEvent builds an audit event with SHA-256 digests of a record
// change.
//
// RevisionEvent hashes the exact JSON that the writer supplies. It records
// actor and target IDs, operation IDs, and timestamps without record values.
//
//   - Creating a record sets AfterSHA256 and leaves BeforeSHA256 empty.
//   - Updating a record sets both digests from the supplied versions.
//   - Deleting a record sets BeforeSHA256 and leaves AfterSHA256 empty.
func RevisionEvent(operation Event, change Change, completedAt time.Time) (Event, error) {
	if err := ValidateChange(change); err != nil {
		return Event{}, changeEventFailure(change, err)
	}

	target := change.Target
	target.Name = ""
	target.Reference = ""
	if target.Kind == TargetKindResource {
		target.URI = revisionResourceURI + target.ID.String()
	} else {
		target.URI = ""
	}

	var actor Actor
	actor.Type = operation.Actor.Type
	actor.ID = operation.Actor.ID
	var entity Entity
	entity.Type = target.Kind
	entity.NodeType = target.NodeType
	entity.ID = target.ID

	var eventContext EventContext
	eventContext.OrgID = operation.Context.OrgID
	eventContext.Source = operation.Context.Source
	eventContext.AuditFormatVersion = AuditFormatRevision
	eventContext.OperationClass = OperationDatabaseChange
	eventContext.Phase = PhaseChange
	eventContext.OperationID = operation.Context.OperationID
	eventContext.ParentOperationID = operation.Context.ParentOperationID
	eventContext.StartedAt = operation.Context.StartedAt
	eventContext.CompletedAt = completedAt.UTC()
	eventContext.Target = &target

	event := Event{
		Verb:    string(changeVerb(change)),
		EventID: change.EventID,
		Actor:   actor,
		Entity:  entity,
		Context: eventContext,
		Delta: &Delta{
			Before:       nil,
			After:        nil,
			Changed:      nil,
			BeforeSHA256: revisionDigest(change.Before),
			AfterSHA256:  revisionDigest(change.After),
		},
		Outcome:        OutcomeCompleted,
		Error:          nil,
		IdempotencyKey: "",
		OccurredAt:     completedAt.UTC(),
		Extra:          nil,
		Protected:      nil,
	}
	if err := ValidateEvent(event); err != nil {
		return Event{}, changeEventFailure(change, err)
	}

	return event, nil
}

func revisionDigest(record json.RawMessage) string {
	if len(record) == 0 {
		return ""
	}

	return sha256Hex(record)
}

const revisionResourceURI = "tack:resource/"

func hasRevisionDigest(delta *Delta) bool {
	return delta != nil && (delta.BeforeSHA256 != "" || delta.AfterSHA256 != "")
}

func validateRevisionEvent(event Event) error {
	if err := validateCompleteEvent(event); err != nil {
		return err
	}

	if event.Context.OperationClass != OperationDatabaseChange ||
		event.Context.Phase != PhaseChange ||
		event.Context.Read != nil || event.Delta == nil {
		return errRevisionPhase
	}

	delta := event.Delta
	if len(delta.Before) != 0 || len(delta.After) != 0 || len(delta.Changed) != 0 ||
		len(event.Extra) != 0 || len(event.Protected) != 0 {
		return errRevisionPayload
	}

	if err := validateRevisionIdentity(event); err != nil {
		return err
	}

	if !hasRevisionDigest(delta) {
		return errRevisionRequired
	}

	for _, digest := range []string{delta.BeforeSHA256, delta.AfterSHA256} {
		if digest != "" && !isSHA256Hex(digest) {
			return errRevisionEncoded
		}
	}

	return nil
}

func validateRevisionIdentity(event Event) error {
	var identity Actor
	identity.Type = event.Actor.Type
	identity.ID = event.Actor.ID
	if event.Actor != identity {
		return errRevisionActor
	}

	target := event.Context.Target
	if target.Name != "" || target.Reference != "" ||
		event.Entity.Name != "" || event.Entity.Identifier != "" {
		return errRevisionTarget
	}

	if target.Kind == TargetKindResource && target.URI != revisionResourceURI+target.ID.String() {
		return errRevisionResource
	}

	if target.Kind != TargetKindResource && target.URI != "" {
		return errRevisionNonResource
	}

	context := event.Context
	if context.Reason != "" || context.Selection != nil || context.RequestPath != "" ||
		context.RequestID != "" || context.TraceID != "" || context.RPC != "" ||
		context.Tool != "" || context.HTTPMethod != "" || event.IdempotencyKey != "" {
		return errRevisionRequest
	}

	return nil
}
