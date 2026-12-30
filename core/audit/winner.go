package audit

import (
	"github.com/google/uuid"
)

// resolveEntry sets the status, change, and evidence of entry from the
// candidates of the entry and the legacy rows of the node. It returns false
// when the entry does not have evidence and the read covers the node's
// history.
//
// A truncated read reads rows by event time, and a row that it did not read
// can have an older event time and a later commit version. After a truncated
// read, an entry with candidates therefore reports partial: it keeps the
// observed latest candidate as Change when the candidates are ordered, and
// it lists the observed candidates.
func resolveEntry(
	entry LastChangeEntry,
	candidates *changeCandidates,
	legacy []legacyEvidence,
	coverage readCoverage,
) (LastChangeEntry, bool) {
	if candidates == nil {
		if len(legacy) > 0 {
			entry.Status = LastChangeUnknown
			entry.LegacyEventIDs = legacyEventIDs(legacy, nil)

			return entry, true
		}

		entry.Status = LastChangePartial

		return entry, !coverage.complete
	}

	if coverage.truncated {
		entry.Status = LastChangePartial
		entry.CandidateEventIDs = candidates.eventIDs()
		if !candidates.ambiguous() {
			winner := candidates.winner()
			entry.Change = &winner
		}

		return entry, true
	}

	if candidates.ambiguous() {
		entry.Status = LastChangeAmbiguousOrder
		entry.CandidateEventIDs = candidates.eventIDs()

		return entry, true
	}

	winner := candidates.winner()
	entry.Change = &winner
	newer := legacyEventIDs(legacy, &winner)
	if len(newer) > 0 {
		entry.Status = LastChangeUnknown
		entry.LegacyEventIDs = newer

		return entry, true
	}

	entry.Status = LastChangeKnown

	return entry, true
}

// legacyEventIDs returns the event IDs of the legacy rows that are not older
// than known, or of every legacy row when known is nil.
func legacyEventIDs(legacy []legacyEvidence, known *LastChange) []uuid.UUID {
	identifiers := []uuid.UUID{}

	for _, evidence := range legacy {
		if known == nil || evidence.notOlderThan(*known) {
			identifiers = append(identifiers, evidence.change.EventID)
		}
	}

	return identifiers
}
