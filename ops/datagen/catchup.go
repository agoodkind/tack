package datagen

import (
	"context"
	"log/slog"
	"time"

	"goodkind.io/tack/core/clock"
	searchdomain "goodkind.io/tack/core/domain/search"
)

// catchUp waits for workers to finish live, access, and cleanup work with an enqueue time
// at or before writesEnded. It also waits for rescan work when MetadataWrites is positive.
// The wait ends when ctx ends or a positive CatchUp expires.
func (m *searchMixed) catchUp(ctx context.Context, writesEnded time.Time) {
	deadline := clock.Now().Add(m.options.CatchUp)
	bounded := m.options.CatchUp > 0
	completed, drainedAfter := false, time.Duration(0)
	classes := searchMixedCatchUpClasses(m.options.MetadataWrites > 0)
	for {
		pending, err := m.backlog.pending(ctx)
		completed = err == nil && caughtUp(pending, writesEnded, classes)
		if completed {
			drainedAfter = clock.Now().Sub(writesEnded)
			break
		}
		if (bounded && clock.Now().After(deadline)) || !waitForSearchMixedSample(ctx) {
			break
		}
	}
	elapsed := clock.Now().Sub(writesEnded)
	m.phases.update(func(phases *searchMixedPhaseStats) {
		phases.catchUp = SearchMixedCatchUp{
			Completed:    completed,
			Elapsed:      elapsed,
			DrainedAfter: drainedAfter,
		}
	})
	slog.InfoContext(
		ctx,
		"qa.datagen.search_mixed_catch_up_finished",
		slog.Bool("completed", completed),
		slog.Duration("elapsed", elapsed),
		slog.Duration("drained_after", drainedAfter),
	)
}

func caughtUp(
	pending map[searchdomain.WorkClass]searchClassBacklog,
	writesEnded time.Time,
	classes []searchdomain.WorkClass,
) bool {
	for _, class := range classes {
		if backlog, found := pending[class]; found && !backlog.oldest.After(writesEnded) {
			return false
		}
	}
	return true
}

// searchMixedWorkClasses returns one entry per class that has age keys,
// in searchdomain.ScheduledWorkClasses order.
func searchMixedWorkClasses(pending map[searchdomain.WorkClass]searchClassBacklog) []SearchMixedWorkClass {
	classes := make([]SearchMixedWorkClass, 0, len(pending))
	for _, class := range searchdomain.ScheduledWorkClasses() {
		if backlog, found := pending[class]; found {
			classes = append(
				classes,
				SearchMixedWorkClass{
					Class:           string(class),
					NonemptyBuckets: backlog.nonemptyBuckets,
					OldestRecord:    backlog.oldestRecord,
				},
			)
		}
	}
	return classes
}

func waitForSearchMixedSample(ctx context.Context) bool {
	timer := time.NewTimer(searchMixedSampleInterval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
