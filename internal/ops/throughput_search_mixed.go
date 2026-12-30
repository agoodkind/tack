package ops

import (
	"time"

	"goodkind.io/tack/internal/datagen"
)

type datagenSearchMixedResult struct {
	datagenSearchLoadResult

	TargetWriteRatePerMinute int                           `json:"target_write_rate_per_minute"`
	PlannedWrites            int                           `json:"planned_writes"`
	Writes                   datagenSearchMixedWrites      `json:"writes"`
	WritesPerMinute          float64                       `json:"writes_per_minute"`
	FreshnessLagMs           datagenSearchMixedFreshness   `json:"freshness_lag_ms"`
	MarkersNotFound          int                           `json:"markers_not_found"`
	MarkersUnsearched        int                           `json:"markers_unsearched"`
	DeletedNodesReturned     int                           `json:"deleted_nodes_returned"`
	DeletesUnverified        int                           `json:"deletes_unverified"`
	MetadataNotFound         int                           `json:"metadata_not_found"`
	MovesUnverified          int                           `json:"moves_unverified"`
	MetadataAbsentBefore     int                           `json:"metadata_absent_before"`
	MetadataPresentBefore    int                           `json:"metadata_present_before"`
	MetadataUncheckedBefore  int                           `json:"metadata_unchecked_before"`
	ProbeErrors              int                           `json:"probe_errors"`
	Endpoints                int                           `json:"endpoints"`
	Tenants                  int                           `json:"tenants"`
	Burst                    datagenSearchMixedBurst       `json:"burst"`
	Sessions                 datagen.SearchMixedSessions   `json:"sessions"`
	PendingDeletion          datagen.SearchMixedPending    `json:"pending_deletion"`
	Revocation               datagenSearchMixedRevocation  `json:"revocation"`
	Rebuild                  datagenSearchMixedRebuild     `json:"rebuild"`
	CatchUp                  datagenSearchMixedCatchUp     `json:"catch_up"`
	Samples                  []datagenSearchMixedSample    `json:"samples"`
	SkippedPhases            []string                      `json:"skipped_phases"`
	CorpusIndex              datagenSearchMixedCorpusIndex `json:"corpus_index"`
}

type datagenSearchMixedWrites struct {
	Created int `json:"created"`
	Edited  int `json:"edited"`
	Deleted int `json:"deleted"`
	// MetadataChanges counts committed property definition changes that enable search for
	// previously excluded values.
	MetadataChanges int `json:"metadata_changes"`
	// Moves counts committed issue moves to projects in other workspaces.
	Moves  int `json:"moves"`
	Failed int `json:"failed"`
}

type datagenSearchMixedFreshness struct {
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
	P99 float64 `json:"p99"`
	Max float64 `json:"max"`
}

type datagenSearchMixedBurst struct {
	Planned         int     `json:"planned"`
	Created         int     `json:"created"`
	Failed          int     `json:"failed"`
	StartedMs       float64 `json:"started_ms"`
	ElapsedMs       float64 `json:"elapsed_ms"`
	WritesPerMinute float64 `json:"writes_per_minute"`
}

type datagenSearchMixedRevocation struct {
	Checks                    int     `json:"checks"`
	PagesWithinCacheLifetime  int     `json:"pages_within_cache_lifetime"`
	ResultsAfterCacheLifetime int     `json:"results_after_cache_lifetime"`
	Unavailable               int     `json:"unavailable"`
	Refused                   bool    `json:"refused"`
	RefusedAfterMs            float64 `json:"refused_after_ms"`
}

type datagenSearchMixedRebuild struct {
	Requested       bool    `json:"requested"`
	TargetIndex     string  `json:"target_index"`
	StartedMs       float64 `json:"started_ms"`
	SwitchedAfterMs float64 `json:"switched_after_ms"`
	FinalState      string  `json:"final_state"`
}

type datagenSearchMixedCatchUp struct {
	Completed bool    `json:"completed"`
	ElapsedMs float64 `json:"elapsed_ms"`
	// DrainedAfterMs is the time in milliseconds from the end of writes to the first reading
	// without pending work with an enqueue time at or before the end of writes.
	// It is 0 when catch-up did not complete.
	DrainedAfterMs float64 `json:"drained_after_ms"`
}

type datagenSearchMixedSample struct {
	OffsetMs            float64                            `json:"offset_ms"`
	OldestPendingWorkMs float64                            `json:"oldest_pending_work_ms"`
	OldestClass         string                             `json:"oldest_class"`
	WorkClasses         []datagen.SearchMixedWorkClass     `json:"work_classes"`
	RebuildState        string                             `json:"rebuild_state"`
	OpenSearchNodes     []datagen.SearchMixedNodeResources `json:"opensearch_nodes"`
	Error               string                             `json:"error,omitempty"`
	FoundationDB        *datagen.SearchMixedFoundationDB   `json:"foundationdb"`
	FoundationDBError   string                             `json:"foundationdb_error,omitempty"`
}

func searchMixedPerMinute(count int, elapsed time.Duration) float64 {
	if elapsed <= 0 {
		return 0
	}

	return float64(count) / elapsed.Minutes()
}
