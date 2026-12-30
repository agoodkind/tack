package audit

import (
	"github.com/google/uuid"
)

// legacyChangeVerbs lists the verbs of legacy rows that can change a node or
// one of its relationships.
var legacyChangeVerbs = []Verb{
	VerbNodeCreate,
	VerbNodeUpdate,
	VerbNodeDelete,
	VerbNodeReferenceRename,
	VerbRelationshipAdd,
	VerbRelationshipUpdate,
	VerbRelationshipRemove,
}

// legacyFailedOutcomes lists the outcomes of legacy rows that did not change
// anything.
var legacyFailedOutcomes = []Outcome{OutcomeError, OutcomeRefused, OutcomeFailed, OutcomePending}

// legacyRelationshipEntityKind is the entity_kind of the legacy rows that
// recorded relationship.add and relationship.remove. Those rows store the
// source node in entity_id and do not store the relation type or the target.
const legacyRelationshipEntityKind = "relationship"

// relationshipIdentity identifies one relationship.
type relationshipIdentity struct {
	sourceID     uuid.UUID
	relationType string
	targetID     uuid.UUID
}

// LastChangeDeriver derives a LastChangeReport for one node from ledger
// rows. Add accepts the rows in any order. The deriver stores the candidates
// of each entry, not the rows.
type LastChangeDeriver struct {
	nodeID        uuid.UUID
	path          string
	historyStart  bool
	fields        map[string]*changeCandidates
	recordPaths   map[string]bool
	relationships map[relationshipIdentity]*changeCandidates
	seenTargets   map[relationshipIdentity]bool
	// legacy stores the legacy node rows. They apply to field entries.
	legacy []legacyEvidence
	// legacyRelationships stores the legacy relationship rows with the node as
	// source. They apply to relationship entries with the node as source.
	legacyRelationships []legacyEvidence
}

// NewLastChangeDeriver returns a deriver for nodeID.
//
// A non-empty path limits the report to that field path and leaves out
// relationships.
//
//	/props/state_id
func NewLastChangeDeriver(nodeID uuid.UUID, path string) *LastChangeDeriver {
	return &LastChangeDeriver{
		nodeID:              nodeID,
		path:                path,
		historyStart:        false,
		fields:              map[string]*changeCandidates{},
		recordPaths:         map[string]bool{},
		relationships:       map[relationshipIdentity]*changeCandidates{},
		seenTargets:         map[relationshipIdentity]bool{},
		legacy:              nil,
		legacyRelationships: nil,
	}
}

// Add records the evidence of one row.
//
// It ignores rows of other nodes, read rows, result rows, and unsuccessful
// changes. It returns an error when the record in a change row is not a JSON
// object.
//
//	Effect: A read leaves the report unchanged.
func (deriver *LastChangeDeriver) Add(row Row) error {
	if row.Context.AuditFormatVersion == AuditFormatRevision {
		return errRevisionReaderRequired
	}

	return deriver.add(row)
}

func (deriver *LastChangeDeriver) add(row Row) error {
	if row.Context.AuditFormatVersion == AuditFormatLegacy {
		deriver.addLegacy(row)

		return nil
	}

	target := row.Context.Target
	if target == nil || (row.Context.AuditFormatVersion != AuditFormatComplete &&
		row.Context.AuditFormatVersion != AuditFormatRevision) {
		return nil
	}

	if target.Kind == TargetKindRelationship &&
		(target.SourceID == deriver.nodeID || target.TargetID == deriver.nodeID) {
		identity := relationshipIdentity{
			sourceID:     target.SourceID,
			relationType: target.RelationType,
			targetID:     target.TargetID,
		}
		deriver.seenTargets[identity] = true
		if successfulChange(row) {
			deriver.addRelationshipChange(identity, row)
		}

		return nil
	}

	if target.Kind == TargetKindNode && target.ID == deriver.nodeID && successfulChange(row) {
		return deriver.addNodeChange(row)
	}

	return nil
}

// successfulChange reports whether row records one committed record change.
func successfulChange(row Row) bool {
	succeeded := row.Outcome == OutcomeCompleted || row.Outcome == OutcomeOK

	return succeeded && row.Context.Phase == PhaseChange && row.Delta != nil
}
