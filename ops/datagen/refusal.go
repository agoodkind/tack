package datagen

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"goodkind.io/tack/core/clock"
)

// awaitRefusal retries the continuation, the replay, and a new search until the server refuses
// every call of a round or the time since membership removal exceeds the cache lifetime plus the
// convergence deadline. It allows pages from requests that start within the cache lifetime after
// membership removal. It counts issues from requests that start after that lifetime. An
// unavailable call counts as unavailable, not as a page, and keeps the round from counting as
// refused. An answered continuation advances the session. Its cursor becomes the replay cursor
// for the next call, including the replay of the same round, and the cursor it returned becomes
// the continuation cursor.
func (m *searchMixed) awaitRefusal(
	ctx context.Context,
	session searchMixedSession,
	cursors revokedCursors,
	removed time.Time,
) (SearchMixedRevocation, error) {
	lifetime := m.cfg.AuthMembershipCacheLifetime
	deadline := removed.Add(lifetime + searchConvergenceDeadline)
	result := SearchMixedRevocation{
		Checks:                    0,
		PagesWithinCacheLifetime:  0,
		ResultsAfterCacheLifetime: 0,
		Unavailable:               0,
		RefusedAfter:              0,
		Refused:                   false,
	}
	for attempt := 0; ; attempt++ {
		refusedAll := true
		for position, kind := range cursors.kinds() {
			call := cursors.call(kind)
			started := clock.Now()
			outcome, page, err := m.revokedSearch(ctx, session, attempt+position, position, call)
			if err != nil {
				return result, err
			}
			result.Checks++
			switch outcome {
			case revokedSearchRefused:
			case revokedSearchUnavailable:
				refusedAll = false
				result.Unavailable++
			case revokedSearchAnswered:
				refusedAll = false
				if started.Sub(removed) <= lifetime {
					result.PagesWithinCacheLifetime++
				} else {
					result.ResultsAfterCacheLifetime += len(page.IDs)
				}
				if call.kind == revokedCursorContinuation {
					cursors = revokedCursors{continuation: page.Cursor, replay: call.cursor}
				}
			}
		}
		if refusedAll {
			result.Refused, result.RefusedAfter = true, clock.Now().Sub(removed)
			return result, nil
		}
		if clock.Now().After(deadline) {
			return result, nil
		}
		if !waitForSearchMixedPoll(ctx) {
			return result, loggedError(
				ctx,
				"qa datagen search-mixed: the command could not verify search refusal after membership removal",
				ctx.Err(),
			)
		}
	}
}

// revokedSearch uses driver number to request call from session and resolve
// results for its tenant. It classifies the response as a page, an authorization
// refusal, or search unavailability. It reports every other error with the
// call's position in the round.
func (m *searchMixed) revokedSearch(
	ctx context.Context,
	session searchMixedSession,
	number int,
	position int,
	call revokedCall,
) (revokedSearchOutcome, searchPage, error) {
	driver := m.driver(number)
	page, err := callSearch(
		ctx,
		driver,
		m.identities(session.tenant, driver),
		session.token,
		session.entry,
		session.query,
		call.cursor,
	)
	if err == nil {
		return revokedSearchAnswered, page, nil
	}
	if isAuthorizationRefusal(err, session.entry) {
		return revokedSearchRefused, searchPage{}, nil
	}
	if isSearchUnavailable(err) {
		return revokedSearchUnavailable, searchPage{}, nil
	}
	slog.ErrorContext(
		ctx,
		"qa.datagen.revoked_search_failed",
		slog.String("entry", session.entry),
		slog.Int("cursor_position", position),
		slog.String("cursor_kind", call.kind),
		slog.String("err", err.Error()),
	)
	return revokedSearchAnswered, searchPage{}, fmt.Errorf(
		"qa datagen search-mixed: the %s search at cursor position %d under %s failed without an authorization refusal: %w",
		call.kind,
		position,
		session.entry,
		err,
	)
}
