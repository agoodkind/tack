package audit

import (
	"slices"
)

func (deriver *LastChangeDeriver) addLegacy(row Row) {
	if !slices.Contains(legacyChangeVerbs, Verb(row.Action)) ||
		slices.Contains(legacyFailedOutcomes, row.Outcome) {
		return
	}

	if row.EntityID != deriver.nodeID {
		return
	}

	evidence := legacyEvidence{change: rowChange(row, LastChangeSet)}
	if row.EntityKind == legacyRelationshipEntityKind {
		deriver.legacyRelationships = append(deriver.legacyRelationships, evidence)

		return
	}

	if Verb(row.Action) == VerbNodeCreate {
		deriver.historyStart = true
	}

	deriver.legacy = append(deriver.legacy, evidence)
}

func (deriver *LastChangeDeriver) addRelationshipChange(identity relationshipIdentity, row Row) {
	effect := LastChangeSet
	if len(row.Delta.After) == 0 && row.Delta.AfterSHA256 == "" {
		effect = LastChangeRemoved
	}

	candidates, ok := deriver.relationships[identity]
	if !ok {
		candidates = &changeCandidates{versioned: nil, unversioned: nil}
		deriver.relationships[identity] = candidates
	}

	candidates.add(rowChange(row, effect))
}

func (deriver *LastChangeDeriver) addNodeChange(row Row) error {
	if len(row.Delta.Before) == 0 {
		deriver.historyStart = true
	}

	before, err := recordPointers(row.Delta.Before)
	if err != nil {
		return err
	}

	after, err := recordPointers(row.Delta.After)
	if err != nil {
		return err
	}

	for path := range before {
		deriver.recordPaths[path] = true
	}

	for path := range after {
		deriver.recordPaths[path] = true
	}

	for _, path := range row.Delta.Changed {
		effect := LastChangeSet
		if before[path] && !after[path] {
			effect = LastChangeRemoved
		}

		candidates, ok := deriver.fields[path]
		if !ok {
			candidates = &changeCandidates{versioned: nil, unversioned: nil}
			deriver.fields[path] = candidates
		}

		candidates.add(rowChange(row, effect))
	}

	return nil
}

// recordPointers returns the set of field paths in one record encoding.
func recordPointers(encoding []byte) (map[string]bool, error) {
	fields, err := recordFields(encoding)
	if err != nil {
		return nil, err
	}

	pointers := make(map[string]bool, len(fields))
	for field := range fields {
		pointers[field.pointer()] = true
	}

	return pointers, nil
}

func rowChange(row Row, effect LastChangeEffect) LastChange {
	return LastChange{
		EventID:       row.EventID,
		Action:        row.Action,
		Outcome:       row.Outcome,
		ActorID:       row.ActorID,
		ActorKind:     row.ActorKind,
		EventTime:     row.EventTime,
		CommitVersion: row.Context.CommitVersion,
		Effect:        effect,
	}
}
