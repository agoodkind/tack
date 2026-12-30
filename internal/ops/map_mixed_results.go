package ops

import (
	"slices"
	"time"

	"goodkind.io/tack/internal/datagen"
)

func searchMixedResult(
	input datagenSearchMixedInput,
	duration time.Duration,
	summary datagen.SearchMixedSummary,
	stop datagenSearchStop,
) datagenSearchMixedResult {
	searches := summary.Search

	return datagenSearchMixedResult{
		datagenSearchLoadResult: searchLoadResult(
			"ops.qa.datagen.search_mixed",
			int64(input.Seed),
			input.Rate,
			input.Concurrency,
			duration,
			searches,
			stop,
		),
		TargetWriteRatePerMinute: input.WriteRate,
		PlannedWrites:            summary.PlannedWrites,
		Writes: datagenSearchMixedWrites{
			Created:         summary.Creates,
			Edited:          summary.Edits,
			Deleted:         summary.Deletes,
			MetadataChanges: summary.Changes.MetadataChanges,
			Moves:           summary.Changes.Moves,
			Failed:          summary.WriteErrors,
		},
		WritesPerMinute: searchMixedPerMinute(
			summary.Creates+summary.Edits+summary.Deletes+summary.Changes.MetadataChanges+summary.Changes.Moves,
			summary.WriteElapsed,
		),
		FreshnessLagMs: datagenSearchMixedFreshness{
			P50: searchLoadMilliseconds(summary.Freshness.P50),
			P95: searchLoadMilliseconds(summary.Freshness.P95),
			P99: searchLoadMilliseconds(summary.Freshness.P99),
			Max: searchLoadMilliseconds(summary.Freshness.Max),
		},
		MarkersNotFound:         summary.MarkersNotFound,
		MarkersUnsearched:       summary.MarkersUnsearched,
		DeletedNodesReturned:    summary.DeletedReturned,
		DeletesUnverified:       summary.DeletesUnverified,
		ProbeErrors:             summary.ProbeErrors,
		MetadataNotFound:        summary.Changes.MetadataNotFound,
		MovesUnverified:         summary.Changes.MovesUnverified,
		MetadataAbsentBefore:    summary.Changes.MetadataAbsentBefore,
		MetadataPresentBefore:   summary.Changes.MetadataPresentBefore,
		MetadataUncheckedBefore: summary.Changes.MetadataUncheckedBefore,
		Endpoints:               summary.Endpoints,
		Tenants:                 summary.Tenants,
		Burst:                   searchMixedBurstResult(summary.Burst),
		Sessions:                summary.Sessions,
		PendingDeletion:         summary.Pending,
		Revocation: datagenSearchMixedRevocation{
			Checks:                    summary.Revocation.Checks,
			PagesWithinCacheLifetime:  summary.Revocation.PagesWithinCacheLifetime,
			ResultsAfterCacheLifetime: summary.Revocation.ResultsAfterCacheLifetime,
			Unavailable:               summary.Revocation.Unavailable,
			Refused:                   summary.Revocation.Refused,
			RefusedAfterMs:            searchLoadMilliseconds(summary.Revocation.RefusedAfter),
		},
		Rebuild: datagenSearchMixedRebuild{
			Requested:       summary.Rebuild.Requested,
			TargetIndex:     summary.Rebuild.TargetIndex,
			StartedMs:       searchLoadMilliseconds(summary.Rebuild.Started),
			SwitchedAfterMs: searchLoadMilliseconds(summary.Rebuild.Switched),
			FinalState:      summary.Rebuild.FinalState,
		},
		CatchUp: datagenSearchMixedCatchUp{
			Completed:      summary.CatchUp.Completed,
			ElapsedMs:      searchLoadMilliseconds(summary.CatchUp.Elapsed),
			DrainedAfterMs: searchLoadMilliseconds(summary.CatchUp.DrainedAfter),
		},
		Samples:       searchMixedSamples(summary.Samples),
		SkippedPhases: slices.Clone(summary.SkippedPhases),
		CorpusIndex:   searchMixedCorpusIndexResult(summary.CorpusIndex),
	}
}

func searchMixedBurstResult(burst datagen.SearchMixedBurst) datagenSearchMixedBurst {
	return datagenSearchMixedBurst{
		Planned:         burst.Planned,
		Created:         burst.Created,
		Failed:          burst.Failed,
		StartedMs:       searchLoadMilliseconds(burst.Started),
		ElapsedMs:       searchLoadMilliseconds(burst.Elapsed),
		WritesPerMinute: searchMixedPerMinute(burst.Created, burst.Elapsed),
	}
}

func searchMixedSamples(samples []datagen.SearchMixedSample) []datagenSearchMixedSample {
	results := make([]datagenSearchMixedSample, 0, len(samples))
	for _, sample := range samples {
		results = append(
			results,
			datagenSearchMixedSample{
				OffsetMs:            searchLoadMilliseconds(sample.Offset),
				OldestPendingWorkMs: searchLoadMilliseconds(sample.OldestPendingWork),
				OldestClass:         sample.OldestClass,
				WorkClasses:         sample.WorkClasses,
				RebuildState:        sample.RebuildState,
				OpenSearchNodes:     sample.Nodes,
				Error:               sample.Error,
				FoundationDB:        sample.FoundationDB,
				FoundationDBError:   sample.FoundationDBError,
			},
		)
	}

	return results
}
