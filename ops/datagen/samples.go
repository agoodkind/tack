package datagen

import (
	"context"
	"fmt"
	"strings"
	"time"

	"goodkind.io/tack/core/clock"
	searchdomain "goodkind.io/tack/core/domain/search"
)

const (
	searchMixedSampleInterval = 2 * time.Second
	// searchMixedNoRebuild is the sample state when FoundationDB does not record an index rebuild.
	searchMixedNoRebuild = "none"
	// searchMixedRebuildFinished is the sample state after the rebuild record disappears.
	searchMixedRebuildFinished = "finished"
)

// searchMixedCatchUpClasses returns the live, access, and cleanup classes.
// It also returns the rescan class when metadata is true.
func searchMixedCatchUpClasses(metadata bool) []searchdomain.WorkClass {
	classes := []searchdomain.WorkClass{
		searchdomain.WorkClassLive,
		searchdomain.WorkClassAccess,
		searchdomain.WorkClassCleanup,
	}
	if metadata {
		classes = append(classes, searchdomain.WorkClassRescan)
	}
	return classes
}

func (m *searchMixed) sampleUntil(
	ctx context.Context,
	windowStarted time.Time,
	stop <-chan struct{},
	done chan<- struct{},
) {
	defer close(done)
	defer func() {
		if recovered := recover(); recovered != nil {
			m.recordPanic(ctx, "qa.datagen.search_mixed_sampler_panicked", fmt.Sprint(recovered))
		}
	}()
	ticker := time.NewTicker(searchMixedSampleInterval)
	defer ticker.Stop()
	for {
		m.recordSample(ctx, windowStarted)
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
	}
}

func (m *searchMixed) recordSample(ctx context.Context, windowStarted time.Time) {
	sample := SearchMixedSample{
		Offset:            clock.Now().Sub(windowStarted),
		OldestPendingWork: 0,
		OldestClass:       "",
		WorkClasses:       nil,
		RebuildState:      "",
		Nodes:             nil,
		Error:             "",
		FoundationDB:      nil,
		FoundationDBError: "",
	}
	problems := make([]string, 0)
	pending, err := m.backlog.pending(ctx)
	if err != nil {
		problems = append(problems, err.Error())
	} else {
		sample.WorkClasses = searchMixedWorkClasses(pending)
	}
	now := clock.Now()
	for class, backlog := range pending {
		if class != searchdomain.WorkClassRebuild && now.Sub(
			backlog.oldest,
		) > sample.OldestPendingWork {
			sample.OldestPendingWork, sample.OldestClass = now.Sub(backlog.oldest), string(class)
		}
	}
	sample.RebuildState, err = m.rebuildState(ctx)
	if err != nil {
		problems = append(problems, err.Error())
	}
	sample.Nodes, err = m.resources.read(ctx)
	if err != nil {
		problems = append(problems, err.Error())
	}
	sample.FoundationDB, err = m.clusterStatus.read(ctx)
	if err != nil {
		sample.FoundationDBError = err.Error()
	}
	sample.Error = strings.Join(problems, "; ")
	m.phases.update(func(phases *searchMixedPhaseStats) {
		phases.samples = append(phases.samples, sample)
		phases.rebuild = rebuildProgress(phases.rebuild, sample)
	})
}

// rebuildProgress records the latest rebuild state and the elapsed time when a sample first
// reports a retiring or finished rebuild.
func rebuildProgress(rebuild SearchMixedRebuildResult, sample SearchMixedSample) SearchMixedRebuildResult {
	if !rebuild.Requested || sample.Offset < rebuild.Started || sample.RebuildState == "" {
		return rebuild
	}
	state := sample.RebuildState
	if state == searchMixedNoRebuild {
		state = searchMixedRebuildFinished
	}
	switched := state == string(searchdomain.RebuildRetiring) || state == searchMixedRebuildFinished
	if switched && rebuild.Switched == 0 {
		rebuild.Switched = sample.Offset - rebuild.Started
	}
	rebuild.FinalState = state
	return rebuild
}

func (m *searchMixed) rebuildState(ctx context.Context) (string, error) {
	rebuild, found, err := m.stores.SearchRebuilds(clock.Wall{}).CurrentRebuild(ctx)
	if err != nil {
		return "", loggedError(
			ctx,
			"qa datagen search-mixed: the command could not read the index rebuild record",
			err,
		)
	}
	if !found {
		return searchMixedNoRebuild, nil
	}
	return string(rebuild.State), nil
}
