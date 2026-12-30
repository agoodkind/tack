package datagen

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/google/uuid"
	"goodkind.io/tack/core/clock"
)

// replay requests the page for cursor again and checks the issue order and next cursor.
// It allows the replay to omit issues that this run deleted before the replay finished.
func (m *searchMixed) replay(
	ctx context.Context,
	session searchMixedSession,
	number int,
	cursor string,
	original searchPage,
	tally *searchMixedTally,
) error {
	replayed, err := m.page(ctx, session, number, cursor, tally)
	if err != nil {
		return err
	}
	tally.replays++
	finished := clock.Now()
	expected := slices.DeleteFunc(
		slices.Clone(original.IDs),
		func(nodeID uuid.UUID) bool {
			return m.deletedBefore(nodeID, finished) && !slices.Contains(replayed.IDs, nodeID)
		},
	)
	if !slices.Equal(expected, replayed.IDs) || replayed.Cursor != original.Cursor {
		tally.replayMismatches++
		slog.ErrorContext(
			ctx,
			"qa.datagen.search_mixed_replay_mismatch",
			slog.String(
				"err",
				fmt.Sprintf(
					"search replay returned issues %v instead of the expected issues %v",
					replayed.IDs,
					expected,
				),
			),
		)
	}
	return nil
}

// checkSessions reads every page of each tenant's read word session and checks that the
// session returns every read issue for that tenant.
func (m *searchMixed) checkSessions(ctx context.Context) {
	expected := [][]uuid.UUID{m.corpus.read, m.corpus.foreignRead}
	for tenant, nodes := range expected {
		tally := searchMixedTally{}
		returned, err := m.traverse(ctx, m.sessionFor(tenant, 0, m.readWord, tenant), 0, "", &tally)
		if errors.Is(err, errSearchMixedSessionExpired) {
			// The session ended before its final page. Skip the missing corpus count for this tenant.
			m.recordSessions(tally)
			continue
		}
		if err != nil {
			slog.ErrorContext(
				ctx,
				"qa.datagen.search_mixed_session_failed",
				slog.String("err", err.Error()),
			)
			tally.continuationErrors++
		}
		for _, nodeID := range nodes {
			if !slices.Contains(returned, nodeID) {
				tally.missingCorpus++
			}
		}
		m.recordSessions(tally)
	}
}

func (m *searchMixed) recordSessions(tally searchMixedTally) {
	m.phases.update(func(phases *searchMixedPhaseStats) {
		sessions := &phases.sessions
		sessions.Checks++
		sessions.Endpoints = len(m.drivers)
		sessions.Pages += tally.pages
		sessions.Replays += tally.replays
		sessions.Unavailable += tally.unavailable
		sessions.ExpiredDuringOutage += tally.expiredDuringOutage
		sessions.ContinuationErrors += tally.continuationErrors
		sessions.MissingCorpusIssues += tally.missingCorpus
		sessions.ReplayMismatches += tally.replayMismatches
		sessions.CrossTenantResults += tally.crossTenant
		sessions.DeletedNodesReturned += tally.deleted
	})
}
