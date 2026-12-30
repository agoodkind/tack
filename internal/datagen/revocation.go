package datagen

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain/org"
)

const (
	revokedCursorContinuation = "continuation"
	revokedCursorReplay       = "replay"
	revokedCursorNewSearch    = "new search"
	// revokedRoundCalls is the largest number of calls in one revocation round.
	revokedRoundCalls = 3
)

// revokedSearchOutcome is the server's answer to one search call after membership removal.
type revokedSearchOutcome int

const (
	// revokedSearchAnswered means the server returned a page.
	revokedSearchAnswered revokedSearchOutcome = iota
	// revokedSearchRefused means the server returned an authorization refusal.
	revokedSearchRefused
	// revokedSearchUnavailable means the server returned the unavailable response.
	revokedSearchUnavailable
)

var errSearchMixedNoContinuation = errors.New(
	"qa datagen search-mixed: the member session did not return a continuation cursor",
)

// checkRevocation opens a read word session as a member of the first tenant and reads two pages.
// It removes the membership and retries the continuation, second page replay, and new search
// to check whether the server refuses them. It then restores the membership with its original role.
func (m *searchMixed) checkRevocation(ctx context.Context) error {
	workspace := m.tenants[0].workspace
	actor := workspace.Actors[revokedActorIndex]
	session := m.sessionFor(0, revokedActorIndex, m.readWord, 0)
	first, second, opening, err := m.openRevokedSession(ctx, session)
	if err != nil {
		m.phases.update(
			func(phases *searchMixedPhaseStats) { phases.revocation.Unavailable += opening },
		)
		return err
	}
	members := m.members
	member, err := findOrgMember(ctx, members, workspace.OrgID, actor.UserID)
	if err != nil {
		return err
	}
	if err := members.RemoveMember(ctx, workspace.OrgID, actor.UserID); err != nil {
		return loggedError(
			ctx,
			"qa datagen search-mixed: the command could not remove the organization membership for user "+actor.UserID.String(),
			err,
		)
	}
	cursors := revokedCursors{continuation: second.Cursor, replay: first.Cursor}
	result, checkErr := m.awaitRefusal(ctx, session, cursors, clock.Now())
	result.Unavailable += opening
	m.phases.update(func(phases *searchMixedPhaseStats) { phases.revocation = result })
	restored := &org.Member{
		ID:        uuid.Nil,
		OrgID:     member.OrgID,
		UserID:    member.UserID,
		Role:      member.Role,
		CreatedAt: time.Time{},
	}
	if err := members.AddMember(context.WithoutCancel(ctx), restored); err != nil {
		joined := errors.Join(
			checkErr,
			fmt.Errorf(
				"qa datagen search-mixed: the command could not restore the organization membership for user %s: %w",
				actor.UserID,
				err,
			),
		)
		slog.ErrorContext(
			ctx,
			"qa.datagen.member_restore_failed",
			slog.String("user_id", actor.UserID.String()),
			slog.String("err", joined.Error()),
		)
		return joined
	}
	return checkErr
}

// revokedCursors stores the session cursors of the revocation check. continuation is the latest
// cursor that the session returned, and it is empty after the session completes. replay is the
// cursor that produced the latest committed page, because the session keeps a replay record for
// that page only.
type revokedCursors struct {
	continuation string
	replay       string
}

// revokedCall is one search of a revocation round.
type revokedCall struct {
	kind   string
	cursor string
}

// kinds returns the continuation, the replay, and the new search of one round. It omits the
// continuation after the session completes.
func (c revokedCursors) kinds() []string {
	kinds := make([]string, 0, revokedRoundCalls)
	if c.continuation != "" {
		kinds = append(kinds, revokedCursorContinuation)
	}
	return append(kinds, revokedCursorReplay, revokedCursorNewSearch)
}

// call returns the search of kind with its current cursor. A new search has no cursor.
func (c revokedCursors) call(kind string) revokedCall {
	cursor := ""
	if kind == revokedCursorContinuation {
		cursor = c.continuation
	}
	if kind == revokedCursorReplay {
		cursor = c.replay
	}
	return revokedCall{kind: kind, cursor: cursor}
}
