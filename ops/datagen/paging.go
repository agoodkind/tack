package datagen

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain"
)

// searchMixedSession represents a public search session for one tenant actor.
// The run requests page p with the driver at offset+p.
type searchMixedSession struct {
	tenant int
	token  string
	entry  string
	query  string
	offset int
}

// searchMixedTally counts the pages and violations of one session check. unavailable counts the
// unavailable responses that the check repeated.
type searchMixedTally struct {
	pages, replays, unavailable, expiredDuringOutage, continuationErrors, missingCorpus, replayMismatches, crossTenant, deleted int
	// answered stores the start time of the last request the server answered in this check.
	// The session stays open for at least sessionIdle after that time.
	answered time.Time
}

func (m *searchMixed) sessionFor(tenant, actor int, query string, offset int) searchMixedSession {
	workspace := m.tenants[tenant].workspace
	return searchMixedSession{
		tenant: tenant,
		token:  workspace.Actors[actor].Token,
		entry:  workspace.Slug,
		query:  query,
		offset: offset,
	}
}

// page requests page number of session with cursor and checks the page that the server answers.
func (m *searchMixed) page(
	ctx context.Context,
	session searchMixedSession,
	number int,
	cursor string,
	tally *searchMixedTally,
) (searchPage, error) {
	page, requested, err := m.answeredPage(ctx, session, number, cursor, tally)
	if err != nil {
		return searchPage{}, err
	}
	tally.pages++
	if len(page.IDs) > m.limits.MaxResults || page.ResponseBytes > m.limits.MaxResponseBytes {
		tally.continuationErrors++
	}
	return page, m.inspect(ctx, session.tenant, page.IDs, requested, tally)
}

// inspect counts results that this run deleted before the request started.
// It checks the other results against their resolve records and counts nodes
// from another organization or nodes that disappeared without a run deletion.
func (m *searchMixed) inspect(
	ctx context.Context,
	tenant int,
	nodeIDs []uuid.UUID,
	requested time.Time,
	tally *searchMixedTally,
) error {
	orgID := m.tenants[tenant].workspace.OrgID
	for _, nodeID := range nodeIDs {
		if m.deletedBefore(nodeID, requested) {
			tally.deleted++
			continue
		}
		resolved, err := m.resolveResult(ctx, nodeID)
		if errors.Is(err, domain.ErrNotFound) {
			// A deletion after the server's read can remove the resolve record
			// before this check reads it.
			if !m.deletedBefore(nodeID, clock.Now()) {
				tally.deleted++
			}
			continue
		}
		if err != nil {
			return loggedError(
				ctx,
				"qa datagen search-mixed: the command could not resolve search result "+nodeID.String(),
				err,
			)
		}
		if resolved.OrgID != orgID {
			tally.crossTenant++
		}
	}
	return nil
}

// traverse requests the remaining session pages, starting with cursor.
// It replays each continuation page with the next driver and returns issues in response order.
func (m *searchMixed) traverse(
	ctx context.Context,
	session searchMixedSession,
	first int,
	cursor string,
	tally *searchMixedTally,
) ([]uuid.UUID, error) {
	seen := make(map[uuid.UUID]struct{})
	cursors := make(map[string]struct{})
	ordered := make([]uuid.UUID, 0)
	for number := first; number < first+maxSearchTraversalPages; number++ {
		page, err := m.page(ctx, session, number, cursor, tally)
		if err != nil {
			return ordered, err
		}
		if cursor != "" {
			if err := m.replay(ctx, session, number+1, cursor, page, tally); err != nil {
				return ordered, err
			}
		}
		for _, nodeID := range page.IDs {
			if _, duplicate := seen[nodeID]; duplicate {
				tally.continuationErrors++
			}
			seen[nodeID] = struct{}{}
			ordered = append(ordered, nodeID)
		}
		if page.Cursor == "" {
			return ordered, nil
		}
		if _, repeated := cursors[page.Cursor]; repeated {
			tally.continuationErrors++
			return ordered, nil
		}
		cursors[page.Cursor], cursor = struct{}{}, page.Cursor
	}
	tally.continuationErrors++
	return ordered, nil
}
