package foundationdb

import (
	searchdomain "goodkind.io/tack/core/domain/search"
)

func modelRepairRecordFor(stored searchModelRepairRecord) searchdomain.ModelRepairRecord {
	return searchdomain.ModelRepairRecord{
		ModelID:        stored.ModelID,
		EpisodeStarted: stored.EpisodeStarted.UTC(),
		Attempts:       stored.Attempts,
		LastAttempt:    stored.LastAttempt.UTC(),
	}
}

func sameModelRepairRecord(left, right searchdomain.ModelRepairRecord) bool {
	return left.ModelID == right.ModelID && left.Attempts == right.Attempts &&
		left.EpisodeStarted.Equal(right.EpisodeStarted) && left.LastAttempt.Equal(right.LastAttempt)
}

func storedModelRepairRecord(record searchdomain.ModelRepairRecord) searchModelRepairRecord {
	return searchModelRepairRecord{
		ModelID:        record.ModelID,
		EpisodeStarted: record.EpisodeStarted,
		Attempts:       record.Attempts,
		LastAttempt:    record.LastAttempt,
	}
}
